package payload

import "time"

// CreditDay is the credit entries of one kind that an organization got on one UTC day.
type CreditDay struct {
	OrganizationId string `json:"organization_id" doc:"The ID of the organization."`
	Day            string `json:"day" format:"date" doc:"The UTC day, as YYYY-MM-DD."`
	Kind           string `json:"kind" enum:"top_up,grant,trial,refund,dispute,dispute_reversal,adjustment" doc:"The kind of the credit entries, such as top_up for credit the organization paid for or grant for credit Stream gave."`
	AmountMicros   int64  `json:"amount_micros" doc:"The sum of the entries, in micros of a US dollar. A refund or a dispute is below 0."`
	Entries        int64  `json:"entries" doc:"The number of credit entries."`
}

// CreditDayPage is a page of every organization's credit per UTC day.
type CreditDayPage struct {
	Items      []CreditDay `json:"items" nullable:"false" doc:"One item for each day, organization and kind, sorted in this order."`
	HasMore    bool        `json:"has_more" doc:"True if another page follows. Then next_cursor is set."`
	NextCursor *string     `json:"next_cursor,omitempty" doc:"The cursor of the next page. Set it as cursor, with the same from and to. It is absent on the last page."`
}

type ListCreditsByDayInput struct {
	From   time.Time `query:"from" timeFormat:"2006-01-02" required:"true" doc:"The first UTC day, as YYYY-MM-DD."`
	To     time.Time `query:"to" timeFormat:"2006-01-02" required:"true" doc:"The last UTC day, as YYYY-MM-DD. It must not be before from. The range between from and to must have 31 days or fewer."`
	Limit  int       `query:"limit" minimum:"1" maximum:"500" doc:"The maximum number of items on the page. Defaults to 500."`
	Cursor string    `query:"cursor" doc:"The next_cursor of the previous page. Set the same from and to as for the previous page."`
}

type ListCreditsByDayOutput struct {
	Body CreditDayPage
}
