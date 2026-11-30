package api

import (
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

func TestARollupWindowThatIsEmptyOrBackwardsIsRefusedBeforeTheHandler(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("rollup", "1"))
	(&Server{}).registerServer(api)
	window := func(from, to string) string {
		return `{"from":"` + from + `","to":"` + to + `"}`
	}

	for name, body := range map[string]string{
		"backwards": window("2026-10-02T00:00:00Z", "2026-10-01T00:00:00Z"),
		"empty":     window("2026-10-01T00:00:00Z", "2026-10-01T00:00:00Z"),
	} {
		refusedAs(t, api.Post("/v1/ops/stats/rollup", strings.NewReader(body)), codeValidationFailed, name, "body.to", "after from")
	}

	recorded := api.Post("/v1/ops/stats/rollup", strings.NewReader(window("2026-10-01T00:00:00Z", "2026-10-02T00:00:00Z")))
	require.Contains(t, recorded.Body.String(), "no database configured", "a window that runs forward reaches the handler")
}
