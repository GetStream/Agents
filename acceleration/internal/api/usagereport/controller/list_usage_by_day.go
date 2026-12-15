package controller

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	apiauth "github.com/GetStream/Vision-Agents/acceleration/internal/api/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/endpoint"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/usagereport/payload"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// ListUsageByDay returns what every organization's apps used and cost over a range of UTC days,
// as the usage service sums it.
type ListUsageByDay struct {
	Deps Deps
}

var _ endpoint.Controller[*payload.ListUsageByDayInput, *payload.ListUsageByDayOutput] = ListUsageByDay{}

func (ListUsageByDay) Spec() endpoint.Spec {
	return endpoint.Spec{
		Name:    "listUsageByDay",
		Summary: "List the usage of all organizations per day",
		Description: "Lists the usage of the apps of all organizations on each UTC day in the range between from and to: " +
			"one item for each day, organization, app, provider, model, byok and organization_tier, " +
			"with what the organization was charged and what the provider charged. A day with no usage has no items. " +
			"The totals of a past day can still grow, because usage events can arrive after the day ends.\n\n" +
			"If the deployment has no usage service, the response is a 400 with the code not_configured. " +
			"If the usage service does not answer, the response is a 503.\n\n" +
			"Only Stream staff can call it, with a management JWT that has the scope `manage` or `activity:read`.",
		Tags:              []string{apiauth.StaffTag},
		StatusDescription: "A page of the usage of all organizations per day",
		Errors: map[int]string{
			http.StatusBadRequest:         "",
			http.StatusUnauthorized:       "",
			http.StatusForbidden:          "",
			http.StatusServiceUnavailable: "",
		},
	}
}

func (c ListUsageByDay) Handle(ctx context.Context, in *payload.ListUsageByDayInput) (*payload.ListUsageByDayOutput, error) {
	if in.To.Before(in.From) {
		return nil, apierr.ErrToBeforeFrom
	}
	if in.To.Sub(in.From) >= usage.MaxReportDays*24*time.Hour {
		return nil, errUsageSpan
	}
	// The usage service refuses a day before year 1, since Postgres has no such day.
	if in.From.Year() < 1 {
		return nil, errUsageFirstYear
	}
	query := usage.DayQuery{From: in.From, To: in.To, Limit: cmp.Or(in.Limit, usage.MaxReportPage), Cursor: in.Cursor}
	// failure reads ctx, not the page's deadline: only a caller that left is not a failure.
	page, cancel := context.WithTimeout(ctx, c.Deps.ReportTimeout())
	defer cancel()
	read, err := c.Deps.Policies().UsageDays(page, query, in.OrganizationTier.Value)
	if err != nil {
		return nil, c.failure(ctx, err, in.Cursor != "")
	}
	answer := payload.UsageDayPage{Items: make([]payload.UsageDay, 0, len(read.Items)), HasMore: read.HasMore}
	for _, item := range read.Items {
		answer.Items = append(answer.Items, payload.UsageDay{
			OrganizationId: item.OrganizationID, AppId: item.AppID, Day: item.Day, Provider: item.Provider, Model: item.Model,
			Byok: item.BYOK, OrganizationTier: item.OrganizationTier, ChargedMicros: item.ChargedMicros,
			VendorCostMicros: item.VendorCostMicros, InputTokens: item.InputTokens, OutputTokens: item.OutputTokens, Requests: item.Requests,
		})
	}
	if read.HasMore {
		answer.NextCursor = &read.NextCursor
	}
	return &payload.ListUsageByDayOutput{Body: answer}, nil
}

// failure is the answer to a report the usage service did not give. The error stays in the log,
// since it names the service's host and repeats its answer.
func (c ListUsageByDay) failure(ctx context.Context, err error, cursor bool) error {
	// A caller that hung up is not a failure of the usage service, so it is not logged as one.
	if ctx.Err() != nil {
		return errUsageAbandoned
	}
	// The router checks every other value first, so a 400 for a request with a cursor is about the cursor.
	if refused, ok := errors.AsType[*usage.StatusError](err); ok && refused.Status == http.StatusBadRequest && cursor {
		return errUsageCursor
	}
	c.Deps.Logger().ErrorContext(ctx, "could not read the usage of every organization from the usage service",
		"request_id", reqctx.RequestIDFrom(ctx), "error", err)
	return apierr.ErrUsageUnavailable
}
