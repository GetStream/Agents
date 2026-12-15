package agentconfig

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/schema"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

type FieldsSuite struct {
	suite.Suite
}

func TestFieldsSuite(t *testing.T) {
	suite.Run(t, new(FieldsSuite))
}

// A config with no greeting would fail on the nil pointer.
func (s *FieldsSuite) TestNoGreetingIsStoredAsEmptyExactText() {
	text, mode := ParseGreeting(nil)

	s.Empty(text)
	s.Equal("exact", mode)
}

// A greeting with no mode, or an empty one, would be stored with a mode the call does not know.
func (s *FieldsSuite) TestAGreetingWithoutAModeIsSaidExactly() {
	empty := schema.GreetingMode("")

	text, mode := ParseGreeting(&schema.Greeting{Text: "Hello"})
	s.Equal("Hello", text)
	s.Equal("exact", mode)

	text, mode = ParseGreeting(&schema.Greeting{Text: "Hello", Mode: &empty})
	s.Equal("Hello", text)
	s.Equal("exact", mode)
}

// A mode that is dropped would say the same words on every call.
func (s *FieldsSuite) TestAGreetingKeepsTheModeSent() {
	variation := schema.GreetingModeVariation

	text, mode := ParseGreeting(&schema.Greeting{Text: "Hello", Mode: &variation})

	s.Equal("Hello", text)
	s.Equal("variation", mode)
}

// An update that leaves resume_history out would reset what the agent stores.
func (s *FieldsSuite) TestResumeHistoryLeftOutKeepsWhatIsStored() {
	stored := s.stored()

	s.Equal(stored, ResumeHistoryOr(stored, nil))
	s.Equal(stored, ResumeHistoryOr(stored, &schema.ResumeHistory{}))
}

// A field written to the wrong place would swap the two caps, and false would not turn tools off.
func (s *FieldsSuite) TestResumeHistorySentReplacesEveryFieldItNames() {
	off, messages, characters := false, 7, 2000

	merged := ResumeHistoryOr(s.stored(), &schema.ResumeHistory{
		IncludeTools: &off, MaxMessages: &messages, MaxCharacters: &characters,
	})

	s.Equal(store.ResumeHistory{IncludeTools: &off, MaxMessages: 7, MaxCharacters: 2000}, merged)
}

func (s *FieldsSuite) stored() store.ResumeHistory {
	on := true
	return store.ResumeHistory{IncludeTools: &on, MaxMessages: 40, MaxCharacters: 9000}
}
