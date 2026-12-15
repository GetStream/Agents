// Package payload holds the wire types of the usage report operations.
package payload

import (
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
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
	HasMore    bool       `json:"has_more" doc:"True if another page follows. Then next_cursor is set."`
	NextCursor *string    `json:"next_cursor,omitempty" doc:"The cursor of the next page. Set it as cursor, with the same from, to and organization_tier. It is absent on the last page."`
}

type ListUsageByDayInput struct {
	From             time.Time                    `query:"from" timeFormat:"2006-01-02" required:"true" doc:"The first UTC day, as YYYY-MM-DD."`
	To               time.Time                    `query:"to" timeFormat:"2006-01-02" required:"true" doc:"The last UTC day, as YYYY-MM-DD. It must not be before from. The range between from and to must have 31 days or fewer."`
	OrganizationTier schema.OptionalParam[string] `query:"organization_tier" enum:"verified,not-verified" doc:"Only the items of this tier. By default, the page has the items of every tier."`
	Limit            int                          `query:"limit" minimum:"1" maximum:"500" doc:"The maximum number of items on the page. Defaults to 500."`
	Cursor           string                       `query:"cursor" doc:"The next_cursor of the previous page. Set the same from, to and organization_tier as for the previous page."`
}

type ListUsageByDayOutput struct {
	Body UsageDayPage
}
