package controller

import (
	"fmt"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// ErrNoUsageReport is the answer on a deployment that has no usage service.
var ErrNoUsageReport = apierr.NotConfigured("usage", "this deployment has no usage service, so it cannot report usage: send the request to a deployment that has one")

var (
	errUsageSpan      = apierr.InvalidRequest(fmt.Sprintf("the range between from and to must have %d days or fewer", usage.MaxReportDays))
	errUsageFirstYear = apierr.InvalidRequest("from must be 0001-01-01 or later")
	errUsageCursor    = apierr.InvalidRequest("cursor does not match this request: set cursor to the next_cursor of the previous page, with the same from, to and organization_tier")
	errCreditCursor   = apierr.InvalidRequest("cursor does not match this request: set cursor to the next_cursor of the previous page, with the same from and to")
	errUsageAbandoned = apierr.InvalidRequest("the caller stopped the request before the report was read")
)
