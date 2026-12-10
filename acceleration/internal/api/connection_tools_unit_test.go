package api

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
)

// ToolOutsideSubsetSuite is the refusal of a validate that names a tool the app's scopes leave
// out (toolOutsideSubset).
type ToolOutsideSubsetSuite struct {
	suite.Suite
}

func TestToolOutsideSubsetSuite(t *testing.T) {
	suite.Run(t, new(ToolOutsideSubsetSuite))
}

// A connector whose tools come only from an http source has no needs_scopes to check, so a
// named tool is never refused for the subset.
func (s *ToolOutsideSubsetSuite) TestAConnectorWithoutAnMCPSourceRefusesNoTool() {
	manifest := core.ResolvedManifest{
		Scopes:      core.ScopePolicy{List: []string{"read", "write"}, Narrowable: true},
		ToolSources: []core.SourceRule{{Kind: core.SourceKindHTTP}},
	}

	s.NoError(toolOutsideSubset(manifest, "custom_weather", []string{"read"}, []string{"get_forecast"}))
}
