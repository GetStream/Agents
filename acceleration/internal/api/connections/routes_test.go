package connections

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/routing"
)

type RoutesSuite struct {
	suite.Suite
}

func TestRoutesSuite(t *testing.T) {
	suite.Run(t, new(RoutesSuite))
}

// A deployment without a database must refuse the operation before the controller reads the nil Store.
func (s *RoutesSuite) TestADeploymentWithoutADatabaseRefusesTakeToolEdits() {
	cfg := huma.Config{
		OpenAPI: &huma.OpenAPI{
			OpenAPI:    "3.1.0",
			Info:       &huma.Info{Title: "test", Version: "0"},
			Components: &huma.Components{Schemas: huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)},
		},
		Formats:       huma.DefaultFormats,
		DefaultFormat: "application/json",
	}
	r := routing.New(routing.WithOpenAPI(cfg))
	Register(r.Prefix("/v1/agents"), deps.Container{})
	request := httptest.NewRequest(http.MethodPut, "/v1/agents/connections/c1/take-tool-edits",
		bytes.NewBufferString(`{"take_tool_edits":true}`))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()

	r.Handler().ServeHTTP(recorder, request)

	s.Equal(http.StatusBadRequest, recorder.Code)
	s.Contains(recorder.Body.String(), "this deployment cannot store connections")
}
