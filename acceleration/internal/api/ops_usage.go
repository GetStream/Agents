package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	apirouting "github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

var (
	errNoUsageReport  = notConfigured("usage", "this deployment cannot read usage")
	errUsageSpan      = invalidRequest(fmt.Sprintf("the range between from and to must have %d days or fewer", usage.MaxReportDays))
	errUsageFirstYear = invalidRequest("from must be 0001-01-01 or later")
	errUsageCursor    = invalidRequest("the cursor is not the next_cursor of a page with the same from, to and organization_tier: set the values of the previous page")
	errUsageAbandoned = invalidRequest("the caller stopped the request before the usage was read")
)

// UsageDay is the usage of one app of an organization with one model on one UTC day.
type UsageDay struct {
	OrganizationId   string `json:"organization_id" doc:"The ID of the organization."`
	AppId            string `json:"app_id" doc:"The ID of the app."`
	Day              string `json:"day" format:"date" doc:"The UTC day, as YYYY-MM-DD."`
	Provider         string `json:"provider" doc:"The provider that did the work. It is empty for work that has no provider."`
	Model            string `json:"model" doc:"The model that did the work. It is empty for work that has no model."`
	Byok             bool   `json:"byok" doc:"If true, the work ran on the organization's own provider key."`
	OrganizationTier string `json:"organization_tier" doc:"The tier of the organization on the day, such as verified or not-verified."`
	ChargedMicros    int64  `json:"charged_micros" doc:"What the organization was charged for the billable work, in micros of a US dollar."`
	VendorCostMicros int64  `json:"vendor_cost_micros" doc:"What the provider charged for all the work, billable or not, in micros of a US dollar."`
	InputTokens      int64  `json:"input_tokens" doc:"The input tokens, without cached input tokens and tokens written to the cache."`
	OutputTokens     int64  `json:"output_tokens" doc:"The output tokens."`
	Requests         int64  `json:"requests" doc:"The number of usage events."`
}

// UsageDayPage is a page of every organization's usage per UTC day.
type UsageDayPage struct {
	Items      []UsageDay `json:"items" nullable:"false" doc:"One item for each day, organization, app, provider, model, byok and organization_tier, sorted in this order."`
	HasMore    bool       `json:"has_more"`
	NextCursor *string    `json:"next_cursor,omitempty" doc:"The cursor of the next page. Set it as cursor, with the same from, to and organization_tier. It is absent on the last page."`
}

type listUsageByDayRequest struct {
	From             time.Time             `query:"from" timeFormat:"2006-01-02" required:"true" doc:"The first UTC day, as YYYY-MM-DD."`
	To               time.Time             `query:"to" timeFormat:"2006-01-02" required:"true" doc:"The last UTC day, as YYYY-MM-DD. It must not be before from. The range between from and to must have 31 days or fewer."`
	OrganizationTier optionalParam[string] `query:"organization_tier" enum:"verified,not-verified" doc:"Only the items of this tier. By default, the page has the items of every tier."`
	Limit            int                   `query:"limit" minimum:"1" maximum:"500" doc:"The maximum number of items on the page. Defaults to 500."`
	Cursor           string                `query:"cursor" doc:"The next_cursor of the previous page. Set the same from, to and organization_tier as for the previous page."`
}

type listUsageByDayResponse struct{ Body UsageDayPage }

// listUsageByDay returns a page of what every organization's apps used and cost over a range of
// UTC days, as the usage service sums it.
func (s *Server) listUsageByDay(ctx context.Context, request *listUsageByDayRequest) (*listUsageByDayResponse, error) {
	if request.To.Before(request.From) {
		return nil, errActivityReversed
	}
	if request.To.Sub(request.From) >= usage.MaxReportDays*24*time.Hour {
		return nil, errUsageSpan
	}
	// The usage service refuses a day before year 1, since Postgres has no such day.
	if request.From.Year() < 1 {
		return nil, errUsageFirstYear
	}
	query := usage.DayQuery{From: request.From, To: request.To, Limit: cmp.Or(request.Limit, usage.MaxReportPage), Cursor: request.Cursor}
	read, ok, err := s.policies.UsageDays(ctx, query, request.OrganizationTier.Value)
	if !ok {
		return nil, s.usageReportFailure(ctx, err, request.Cursor != "")
	}
	answer := UsageDayPage{Items: make([]UsageDay, 0, len(read.Items)), HasMore: read.HasMore}
	for _, item := range read.Items {
		answer.Items = append(answer.Items, UsageDay{
			OrganizationId: item.OrganizationID, AppId: item.AppID, Day: item.Day, Provider: item.Provider, Model: item.Model,
			Byok: item.BYOK, OrganizationTier: item.OrganizationTier, ChargedMicros: item.ChargedMicros,
			VendorCostMicros: item.VendorCostMicros, InputTokens: item.InputTokens, OutputTokens: item.OutputTokens, Requests: item.Requests,
		})
	}
	if read.HasMore {
		answer.NextCursor = &read.NextCursor
	}
	return &listUsageByDayResponse{Body: answer}, nil
}

// usageReportFailure is the answer to a report the usage service did not give. The error stays
// in the log, since it names the service's host and repeats its answer.
func (s *Server) usageReportFailure(ctx context.Context, err error, cursor bool) error {
	if err == nil {
		return errNoUsageReport
	}
	// A caller that hung up is not a failure of the usage service, so it is not logged as one.
	if ctx.Err() != nil {
		return errUsageAbandoned
	}
	// The router checks every other value first, so a 400 for a request with a cursor is about the cursor.
	if refused, ok := errors.AsType[*usage.StatusError](err); ok && refused.Status == http.StatusBadRequest && cursor {
		return errUsageCursor
	}
	s.logger.Error("could not read the usage of every organization from the usage service", "error", err)
	return errUsageUnavailable
}

// registerUsageByDay declares Stream staff's read of every organization's usage per UTC day.
func (s *Server) registerUsageByDay(route *apirouting.Router) {
	route.Get("/usage", apirouting.LegacyHumaController(huma.Operation{
		OperationID: "listUsageByDay",
		Summary:     "List the usage of all organizations per day",
		Description: "Lists the usage of the apps of all organizations on each UTC day in the range between from and to: " +
			"one item for each day, organization, app, provider, model, byok and organization_tier, " +
			"with what the organization was charged and what the provider charged. A day with no usage has no items. " +
			"The totals of a past day can still grow, because usage events can arrive after the day ends.\n\n" +
			"If the deployment has no usage service, the response is a 400 with the code not_configured. " +
			"If the usage service does not answer, the response is a 503.\n\n" +
			"Only Stream staff can call it, with a management JWT that has the scope `manage` or `activity:read`.",
		Tags:      []string{staffTag},
		Security:  activitySecurity,
		Responses: map[string]*huma.Response{"200": {Description: "A page of the usage of all organizations per day"}},
		Errors:    []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusServiceUnavailable},
	}, s.listUsageByDay))
}
