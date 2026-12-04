package api

import (
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

func TestASuspensionIsRefusedBeforeTheHandlerForAReasonOrActorOfNothing(t *testing.T) {
	_, api := humatest.New(t, huma.DefaultConfig("suspensions", "1"))
	(&Server{}).registerSuspensions(api)
	path := "/v1/ops/customers/app/telephony-suspension"

	for name, test := range map[string]struct {
		body string
		says string
	}{
		"a blank reason":   {`{"reason":" \t","suspended_by":"ops@getstream.io"}`, "body.reason"},
		"a blank actor":    {`{"reason":"fraud","suspended_by":"\n"}`, "body.suspended_by"},
		"an empty reason":  {`{"reason":"","suspended_by":"ops@getstream.io"}`, "body.reason"},
		"no actor":         {`{"reason":"fraud"}`, "suspended_by"},
		"a reason too big": {`{"reason":"` + strings.Repeat("a", 4097) + `","suspended_by":"ops"}`, "body.reason"},
	} {
		refusedAs(t, api.Put(path, strings.NewReader(test.body)), codeValidationFailed, name, test.says)
	}

	recorded := api.Put(path, strings.NewReader(`{"reason":"fraud","suspended_by":"ops@getstream.io"}`))
	require.Contains(t, recorded.Body.String(), "not_configured", "a suspension fine on its own reaches the handler")
}
