package providers_test

import (
	"io/fs"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/core"
	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
)

// SetupStepsSuite reads the setup steps of the connectors whose client the app creates by hand
// at the provider. A dashboard shows them before the first consent.
type SetupStepsSuite struct {
	suite.Suite
}

func TestSetupStepsSuite(t *testing.T) {
	suite.Run(t, new(SetupStepsSuite))
}

func (s *SetupStepsSuite) manifest(id string) core.Manifest {
	raw, err := fs.ReadFile(providers.FS, id+".yaml")
	s.Require().NoError(err)
	manifest, err := core.ParseManifest(raw)
	s.Require().NoError(err)
	return manifest
}

// A person who reads only the steps must learn where the provider's client goes. Defects caught:
// a step list that leaves out the redirect URI, or the PUT that stores the client.
func (s *SetupStepsSuite) TestTheStepsOfGongAndLinearAppTellWhereTheClientGoes() {
	for id, page := range map[string]string{
		"gong":       "https://help.gong.io/docs/create-an-integration-to-connect-to-the-mcp-server",
		"linear_app": "https://linear.app/settings/api/applications/new",
	} {
		manifest := s.manifest(id)

		s.Equal(page, manifest.Setup.URL, id)
		var text string
		for _, step := range manifest.Setup.Steps {
			text += step.Description + "\n"
		}
		s.Contains(text, "redirect URI shown on this page", id)
		s.Contains(text, "PUT /v1/agents/connectors/"+id+"/oauth-client", id)
	}
}
