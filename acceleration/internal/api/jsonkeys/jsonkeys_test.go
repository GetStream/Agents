package jsonkeys

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

type CheckSuite struct {
	suite.Suite
}

func TestCheckSuite(t *testing.T) {
	suite.Run(t, new(CheckSuite))
}

func (s *CheckSuite) TestAKeyInAnotherCaseRepeatsTheEarlierOne() {
	s.Equal(&RepeatedKeyError{Location: "body.NAME", Earlier: "name"}, s.check(`{"name":"ok","NAME":"   "}`))
}

func (s *CheckSuite) TestAKeySentTwiceInTheSameCaseIsARepeat() {
	s.Equal(&RepeatedKeyError{Location: "body.name", Earlier: "name"}, s.check(`{"name":"ok","name":"   "}`))
}

func (s *CheckSuite) TestKeysThatDifferByMoreThanCaseAreNotARepeat() {
	s.Nil(s.check(`{"name":"ok","named":"x","nam":"y","Name1":"z"}`))
}

func (s *CheckSuite) TestARepeatInANestedObjectIsNamedByItsPath() {
	s.Equal(&RepeatedKeyError{Location: "body.memory.ENABLED", Earlier: "enabled"},
		s.check(`{"memory":{"enabled":true,"ENABLED":false}}`))
}

// Each object has keys of its own, so the same key in two of them is not a repeat.
func (s *CheckSuite) TestTheSameKeyInTwoSiblingObjectsIsNotARepeat() {
	s.Nil(s.check(`{"a":{"x":1},"b":{"X":1}}`))
	s.Nil(s.check(`[{"x":1},{"X":1}]`))
}

// A key of a nested object is not a key of the object around it.
func (s *CheckSuite) TestAKeyOfAnInnerObjectDoesNotRepeatAKeyOfTheOuterOne() {
	s.Nil(s.check(`{"name":"a","memory":{"NAME":"b"}}`))
	s.Nil(s.check(`{"memory":{"NAME":"b"},"name":"a"}`))
}

func (s *CheckSuite) TestARepeatInAnObjectInAnArrayIsNamedByItsIndex() {
	s.Equal(&RepeatedKeyError{Location: "body.items[1].B", Earlier: "b"},
		s.check(`{"items":[{"b":1},{"a":[1,{"b":2}],"b":1,"B":2}]}`))
}

func (s *CheckSuite) TestARepeatDeepInsideIsFound() {
	depth := 200
	document := strings.Repeat(`{"x":`, depth) + `{"k":1,"K":2}` + strings.Repeat(`}`, depth)
	expected := "body" + strings.Repeat(".x", depth) + ".K"

	s.Equal(&RepeatedKeyError{Location: expected, Earlier: "k"}, s.check(document))
}

// Text inside a string value is not read as keys, even when it looks like an object.
func (s *CheckSuite) TestBracesAndQuotesInsideAStringAreNotKeys() {
	s.Nil(s.check(`{"text":"{\"name\":1,\"NAME\":2}","name":"}","other":"name"}`))
	s.Nil(s.check(`{"a\"b":1,"A\"c":2}`))
}

func (s *CheckSuite) TestAnEscapedKeyIsTheKeyItSpells() {
	s.Equal(&RepeatedKeyError{Location: "body.name", Earlier: "name"}, s.check(`{"name":1,"name":2}`))
}

// encoding/json matches keys with Unicode simple case folding, where the Kelvin sign is a K and the long s is an s.
// Lowercasing would miss the long s: strings.ToLower leaves it as it is.
func (s *CheckSuite) TestKeysEqualUnderUnicodeCaseFoldingAreARepeat() {
	s.Equal(&RepeatedKeyError{Location: "body.Kind", Earlier: "kind"}, s.check(`{"kind":1,"Kind":2}`))
	s.Equal(&RepeatedKeyError{Location: "body.aſſertion", Earlier: "assertion"},
		s.check(`{"assertion":"a","aſſertion":"b"}`))
}

// The keys the tests above call repeats are the keys encoding/json fills one field from, which is why they are
// refused.
func (s *CheckSuite) TestEncodingJSONFillsOneFieldFromEveryKeyCheckFoldsTogether() {
	var request struct {
		Kind      string `json:"kind"`
		Assertion string `json:"assertion"`
	}
	s.Require().NoError(json.Unmarshal([]byte(`{"Kind":"k","aſſertion":"a"}`), &request))

	s.Equal("k", request.Kind)
	s.Equal("a", request.Assertion)
}

// A number too large for a float64 is still JSON, and the keys after it are still read.
func (s *CheckSuite) TestARepeatAfterANumberTooLargeForAFloatIsFound() {
	s.Equal(&RepeatedKeyError{Location: "body.A", Earlier: "a"}, s.check(`{"n":1e400,"a":1,"A":2}`))
}

func (s *CheckSuite) TestADocumentWithNoObjectHasNoRepeat() {
	for _, document := range []string{`[]`, `[1,"a",null]`, `"name"`, `null`, `5`, `{}`} {
		s.Nil(s.check(document), document)
	}
}

// Check is for JSON that decoded already, but text that is not JSON must still end the walk rather than loop on the
// token it cannot read.
func (s *CheckSuite) TestTextThatIsNotJSONHasNoRepeat() {
	for _, text := range []string{`{1:2}`, `{"a":}`, `{"a"`, `[1,`, ``} {
		s.NoError(Check([]byte(text), "body"), text)
	}
}

func (s *CheckSuite) TestTheMessageNamesTheKeyAndTheKeyItRepeats() {
	s.EqualError(s.check(`{"memory":{"enabled":true,"ENABLED":false}}`),
		`body.memory.ENABLED repeats the key "enabled": send each key once`)
}

// A caller picks the keys, so a long one is cut before it goes back in a message.
func (s *CheckSuite) TestALongKeyIsCutInTheMessage() {
	long := strings.Repeat("n", 3*quote.Limit)

	message := s.check(`{"` + long + `":1,"` + strings.ToUpper(long) + `":2}`).Error()

	s.Less(len(message), 3*quote.Limit, message)
	s.Contains(message, "repeats the key")
}

func (s *CheckSuite) check(document string) *RepeatedKeyError {
	s.Require().True(json.Valid([]byte(document)), "the test's document is JSON")
	err := Check([]byte(document), "body")
	if err == nil {
		return nil
	}
	repeated, ok := errors.AsType[*RepeatedKeyError](err)
	s.Require().True(ok, "%T", err)
	return repeated
}
