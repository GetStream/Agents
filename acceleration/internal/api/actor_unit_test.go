package api

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/suite"
)

// TrimmedToSuite covers trimmedTo, which keeps a caller's name short for an audit row or a log line.
type TrimmedToSuite struct {
	suite.Suite
}

func TestTrimmedToSuite(t *testing.T) {
	suite.Run(t, new(TrimmedToSuite))
}

func (s *TrimmedToSuite) TestAShortValueLosesOnlyItsOuterSpace() {
	s.Equal("Ada Lovelace", trimmedTo("  Ada Lovelace \t", actorNameLimit))
}

func (s *TrimmedToSuite) TestALongValueIsCutAtTheLimit() {
	s.Equal(strings.Repeat("n", 10), trimmedTo(" "+strings.Repeat("n", 50), 10))
}

// The ceiling falls inside the second byte of a two-byte character, so the cut moves back.
func (s *TrimmedToSuite) TestACharacterCrossingTheLimitIsDroppedWhole() {
	got := trimmedTo(strings.Repeat("n", 9)+"é"+"tail", 10)

	s.Equal(strings.Repeat("n", 9), got)
	s.True(utf8.ValidString(got))
}
