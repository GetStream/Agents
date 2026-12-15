package controller

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// dayQuery builds the query for one page of a report. It refuses a range that the usage service
// would refuse, so the caller gets a 400 that names the problem instead of a 503.
func dayQuery(from, to time.Time, limit int, cursor string) (usage.DayQuery, error) {
	if to.Before(from) {
		return usage.DayQuery{}, apierr.ErrToBeforeFrom
	}
	if to.Sub(from) >= usage.MaxReportDays*24*time.Hour {
		return usage.DayQuery{}, errUsageSpan
	}
	// The usage service refuses a day before year 1, since Postgres has no such day.
	if from.Year() < 1 {
		return usage.DayQuery{}, errUsageFirstYear
	}
	return usage.DayQuery{From: from, To: to, Limit: cmp.Or(limit, usage.MaxReportPage), Cursor: cursor}, nil
}

// dayReport is one of the reports the usage service sums per UTC day.
type dayReport struct {
	// unread is the log message when the usage service does not give the report.
	unread string
	// wrongCursor is the answer when the usage service refuses the cursor of a request.
	wrongCursor error
}

var (
	usageReport  = dayReport{unread: "could not read the usage of every organization from the usage service", wrongCursor: errUsageCursor}
	creditReport = dayReport{unread: "could not read the credit of every organization from the usage service", wrongCursor: errCreditCursor}
)

// failure is the answer to a report the usage service did not give. The error stays in the log,
// since it names the service's host and repeats its answer.
func (r dayReport) failure(ctx context.Context, logger *slog.Logger, err error, cursor bool) error {
	// A caller that hung up is not a failure of the usage service, so it is not logged as one.
	if ctx.Err() != nil {
		return errUsageAbandoned
	}
	// The router checks every other value first, so a 400 for a request with a cursor is about the cursor.
	if refused, ok := errors.AsType[*usage.StatusError](err); ok && refused.Status == http.StatusBadRequest && cursor {
		return r.wrongCursor
	}
	logger.ErrorContext(ctx, r.unread, "request_id", reqctx.RequestIDFrom(ctx), "error", err)
	return apierr.ErrUsageUnavailable
}
