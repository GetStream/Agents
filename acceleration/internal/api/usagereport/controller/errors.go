package controller

import (
	"fmt"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/usage"
)

// ErrNoUsageReport is the answer on a deployment that has no usage service.
var ErrNoUsageReport = apierr.NotConfigured("usage", "this deployment cannot read usage")

var (
	errUsageSpan      = apierr.InvalidRequest(fmt.Sprintf("the range between from and to must have %d days or fewer", usage.MaxReportDays))
	errUsageFirstYear = apierr.InvalidRequest("from must be 0001-01-01 or later")
	errUsageCursor    = apierr.InvalidRequest("the cursor is not the next_cursor of a page with the same from, to and organization_tier: set the values of the previous page")
	errUsageAbandoned = apierr.InvalidRequest("the caller stopped the request before the usage was read")
)
