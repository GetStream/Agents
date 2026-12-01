package agentconfig

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type ResolveSuite struct {
	suite.Suite
}

func TestResolveSuite(t *testing.T) {
	suite.Run(t, new(ResolveSuite))
}

// A config picked over the other would leave the caller wondering why the second name had no effect.
func (s *ResolveSuite) TestBothConfigIDAndAgentIsRefused() {
	id, name := "cfg_1", "docs"

	found, err := Resolve(s.T().Context(), new(store.Store), nil, "app", &id, &name)

	s.Equal(apierr.InvalidRequest("name an agent by config_id or by agent, not both"), err)
	s.Nil(found)
}

// A deployment with no database would panic on the config a caller names by id.
func (s *ResolveSuite) TestAConfigIDWithoutStoreIsRefusedAsNotConfigured() {
	id := "cfg_1"

	found, err := Resolve(s.T().Context(), nil, nil, "app", &id, nil)

	s.Equal(apierr.ErrNoConfigs, err)
	s.Nil(found)
}

// A deployment with no database would panic on the config a caller names by name.
func (s *ResolveSuite) TestAnAgentNameWithoutStoreIsRefusedAsNotConfigured() {
	name := "docs"

	found, err := Resolve(s.T().Context(), nil, nil, "app", nil, &name)

	s.Equal(apierr.ErrNoConfigs, err)
	s.Nil(found)
}

// A request that names no agent would be refused on a deployment with no database, and would cost a read of the
// caller's teams on every other one: reading either of the two nil arguments panics here.
func (s *ResolveSuite) TestNoConfigIDAndNoAgentAnswersNothingWithoutReadingStoreOrTeams() {
	found, err := Resolve(s.T().Context(), nil, nil, "app", nil, nil)

	s.NoError(err)
	s.Nil(found)
}

// A client that sends an empty string means no agent, as one that leaves the field out does.
func (s *ResolveSuite) TestAnEmptyConfigIDAndAgentAnswerNothingWithoutReadingStoreOrTeams() {
	empty := ""

	found, err := Resolve(s.T().Context(), nil, nil, "app", &empty, &empty)

	s.NoError(err)
	s.Nil(found)
}
