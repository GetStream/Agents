package api

import (
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"
)

// ToolChangeSchemasSuite pins the description of each type that a validate uses to show what
// changed in a tool or in the server instructions.
type ToolChangeSchemasSuite struct {
	suite.Suite
}

func TestToolChangeSchemasSuite(t *testing.T) {
	suite.Run(t, new(ToolChangeSchemasSuite))
}

// description is the description of the named type in the rendered spec.
func (s *ToolChangeSchemasSuite) description(name string) string {
	schema := (&Server{}).newAPI(chi.NewRouter()).OpenAPI().Components.Schemas.Map()[name]
	s.Require().NotNil(schema, name)
	return schema.Description
}

func (s *ToolChangeSchemasSuite) TestAToolChangeHasADescription() {
	s.Equal("A tool that the provider changed: the version that is pinned and the version that the provider lists now.",
		s.description("ConnectionToolChange"))
}

func (s *ToolChangeSchemasSuite) TestAToolVersionHasADescription() {
	s.Equal("One version of a tool: its description, its input schema and the digest of its definition.",
		s.description("ConnectionToolVersion"))
}

func (s *ToolChangeSchemasSuite) TestAnInstructionsChangeHasADescription() {
	s.Equal("The instructions of an MCP server after the server changed them: the version that is pinned and the version that the server sends now.",
		s.description("ConnectionInstructionsChange"))
}

func (s *ToolChangeSchemasSuite) TestAnInstructionsVersionHasADescription() {
	s.Equal("One version of the instructions of an MCP server: its text and its digest.",
		s.description("ConnectionInstructionsVersion"))
}

// An audit row that an earlier release wrote has no taken text, so the field says it can be absent.
func (s *ToolChangeSchemasSuite) TestTheTakenTextOfAnEarlierReleaseIsAbsent() {
	properties := (&Server{}).newAPI(chi.NewRouter()).OpenAPI().Components.Schemas.Map()["ApprovedConnectionTool"].Properties

	s.Contains(properties["taken"].Description,
		"It is absent in a row that an earlier release of the router wrote without this text.")
}

// The validate takes an edit only for a custom connector with the setting on, and not for a tool whose
// digest an agent config sets.
func (s *ToolChangeSchemasSuite) TestTheValidateSaysWhichEditsItTakes() {
	rendered, err := Spec()
	s.Require().NoError(err)
	var spec struct {
		Paths map[string]map[string]struct {
			Description string `yaml:"description"`
		} `yaml:"paths"`
	}
	s.Require().NoError(yaml.Unmarshal(rendered, &spec))

	description := spec.Paths["/v1/agents/connections/{id}/validate"]["post"].Description

	s.Contains(description, "If the connection is of a custom connector and its take_tool_edits is true, the validate pins the changed "+
		"tools and instructions at the version listed now.")
	s.Contains(description, "A tool whose schema_digest an agent config sets is not taken: "+
		"sessions do not use it until the config is saved with the new digest.")
}
