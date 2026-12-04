package api

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

func TestTheActivityListIsRefusedBeforeTheHandlerForARangeOrAnIdItCannotRead(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("activity", "1"))
	(&Server{}).registerActivity(api)
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	day := func(offset int) string { return from.AddDate(0, 0, offset).Format(time.DateOnly) }
	list := func(to int, more string) string {
		return "/v1/ops/activity?from=" + day(0) + "&to=" + day(to) + more
	}

	for name, test := range map[string]struct {
		path string
		says string
	}{
		"a range backwards":           {list(-1, ""), "before from"},
		"a range past what is kept":   {list(store.ActivityKeepDays, ""), "400 days"},
		"a NUL in the organization":   {list(0, "&org_id=a%00b"), "query.org_id"},
		"bytes that are not UTF-8":    {list(0, "&org_id=org-%c3%28"), "query.org_id"},
		"a NUL in the app":            {list(0, "&app_id=%00"), "query.app_id"},
		"an app that is not UTF-8":    {list(0, "&app_id=%ff"), "query.app_id"},
		"a missing from":              {"/v1/ops/activity?to=" + day(0), "query.from"},
		"a limit past the maximum":    {list(0, "&limit=1001"), "query.limit"},
		"a from that is not a day":    {"/v1/ops/activity?from=" + url.QueryEscape("yesterday") + "&to=" + day(0), "query.from"},
		"a range backwards and a NUL": {list(-1, "&app_id=%00"), "query.app_id"},
	} {
		refusedAs(t, api.Get(test.path), codeValidationFailed, name, test.says)
	}

	for name, path := range map[string]string{
		"one day":                  list(0, ""),
		"the longest range kept":   list(store.ActivityKeepDays-1, ""),
		"an organization and app":  list(0, "&org_id=org&app_id=app"),
		"empty filters":            list(0, "&org_id=&app_id="),
		"accented text in filters": list(0, "&org_id=%C3%A9&app_id=%E2%9C%93"),
	} {
		require.Contains(t, api.Get(path).Body.String(), "not_configured", name+": it reaches the handler")
	}
}

func TestAnOrganizationActivityIsRefusedASinceBeyondTheHorizon(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("org-activity", "1"))
	(&Server{}).registerOrganizationActivity(api)
	since := func(age time.Duration) string {
		return "?since=" + url.QueryEscape(time.Now().Add(-age).UTC().Format(time.RFC3339))
	}
	path := "/v1/ops/orgs/org/activity"

	refusedAs(t, api.Get(path+since(activityHorizon+time.Hour)), codeValidationFailed, "past the horizon", "90 days", "query.since")
	refusedAs(t, api.Get(path+"?since=yesterday"), codeValidationFailed, "no time", "query.since")
	refusedAs(t, api.Get("/v1/ops/orgs/"+strings.Repeat("o", 256)+"/activity"), codeValidationFailed, "an id too long", "org_id")

	for name, query := range map[string]string{
		"no since":             "",
		"just inside":          since(activityHorizon - time.Hour),
		"a month ago":          since(activityWindow),
		"a time in the future": since(-time.Hour),
	} {
		require.Contains(t, api.Get(path+query).Body.String(), "not_configured", name+": it reaches the handler")
	}
}
