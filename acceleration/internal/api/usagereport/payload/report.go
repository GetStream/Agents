package payload

import "time"

// DayRange is the range of UTC days a report reads.
type DayRange struct {
	From time.Time `query:"from" timeFormat:"2006-01-02" required:"true" doc:"The first UTC day, as YYYY-MM-DD."`
	To   time.Time `query:"to" timeFormat:"2006-01-02" required:"true" doc:"The last UTC day, as YYYY-MM-DD. It must not be before from. The range between from and to must have 31 days or fewer."`
}

// PageLimit is the size of a page of a report.
type PageLimit struct {
	Limit int `query:"limit" minimum:"1" maximum:"500" doc:"The maximum number of items on the page. Defaults to 500."`
}
