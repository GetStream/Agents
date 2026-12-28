package schema

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type PtrSuite struct {
	suite.Suite
}

func TestPtrSuite(t *testing.T) {
	suite.Run(t, new(PtrSuite))
}

// A field left out would panic, and one that was sent would be lost.
func (s *PtrSuite) TestValueIsTheZeroValueOnlyWhenTheFieldIsLeftOut() {
	sent := 7

	s.Equal(7, Value(&sent))
	s.Zero(Value[int](nil))
}

// An explicit false or 0 would be taken for a field left out, and could never turn a setting off.
func (s *PtrSuite) TestOverrideTakesWhatWasSentAndKeepsTheBaseOtherwise() {
	off := false

	s.False(Override(true, &off))
	s.True(Override(true, nil))
}

// An unset field would be sent back as an empty string.
func (s *PtrSuite) TestOptionalIsNilOnlyForAnEmptyString() {
	s.Nil(Optional(""))
	s.Equal("docs", *Optional("docs"))
}
