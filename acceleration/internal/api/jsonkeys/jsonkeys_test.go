package jsonkeys

import (
	"encoding/json"
	"errors"
	"reflect"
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
	s.Equal(&RepeatedKeyError{Location: "body.NAME", Earlier: "name"}, s.check(`{"name":"ok","NAME":"   "}`, new(named)))
}

func (s *CheckSuite) TestAKeySentTwiceInTheSameCaseIsARepeat() {
	s.Equal(&RepeatedKeyError{Location: "body.name", Earlier: "name"}, s.check(`{"name":"ok","name":"   "}`, new(named)))
}

func (s *CheckSuite) TestKeysThatDifferByMoreThanCaseAreNotARepeat() {
	s.Nil(s.check(`{"name":"ok","named":"x","nam":"y","Name1":"z"}`, new(struct {
		Name  string `json:"name"`
		Named string `json:"named"`
		Nam   string `json:"nam"`
		Name1 string
	})))
}

func (s *CheckSuite) TestARepeatInANestedObjectIsNamedByItsPath() {
	s.Equal(&RepeatedKeyError{Location: "body.memory.ENABLED", Earlier: "enabled"},
		s.check(`{"memory":{"enabled":true,"ENABLED":false}}`, new(withMemory)))
}

// Each object has keys of its own, so the same key in two of them is not a repeat.
func (s *CheckSuite) TestTheSameKeyInTwoSiblingObjectsIsNotARepeat() {
	type x struct {
		X int `json:"x"`
	}
	s.Nil(s.check(`{"a":{"x":1},"b":{"X":1}}`, new(struct {
		A x `json:"a"`
		B x `json:"b"`
	})))
	s.Nil(s.check(`[{"x":1},{"X":1}]`, new([]x)))
}

// A key of a nested object is not a key of the object around it.
func (s *CheckSuite) TestAKeyOfAnInnerObjectDoesNotRepeatAKeyOfTheOuterOne() {
	type nested struct {
		Name   string `json:"name"`
		Memory named  `json:"memory"`
	}
	s.Nil(s.check(`{"name":"a","memory":{"NAME":"b"}}`, new(nested)))
	s.Nil(s.check(`{"memory":{"NAME":"b"},"name":"a"}`, new(nested)))
}

func (s *CheckSuite) TestARepeatInAnObjectInAnArrayIsNamedByItsIndex() {
	s.Equal(&RepeatedKeyError{Location: "body.items[1].B", Earlier: "b"},
		s.check(`{"items":[{"b":1},{"a":[1,{"b":2}],"b":1,"B":2}]}`, new(struct {
			Items []struct {
				A []any `json:"a"`
				B int   `json:"b"`
			} `json:"items"`
		})))
}

func (s *CheckSuite) TestARepeatDeepInsideIsFound() {
	depth := 200
	document := strings.Repeat(`{"x":`, depth) + `{"k":1,"K":2}` + strings.Repeat(`}`, depth)
	expected := "body" + strings.Repeat(".x", depth) + ".K"

	s.Equal(&RepeatedKeyError{Location: expected, Earlier: "k"}, s.check(document, new(node)))
}

// Text inside a string value is not read as keys, even when it looks like an object.
func (s *CheckSuite) TestBracesAndQuotesInsideAStringAreNotKeys() {
	s.Nil(s.check(`{"text":"{\"name\":1,\"NAME\":2}","name":"}","other":"name"}`, new(struct {
		Text  string `json:"text"`
		Name  string `json:"name"`
		Other string `json:"other"`
	})))
}

// "\u006eame" spells name, and encoding/json fills the name field from it.
func (s *CheckSuite) TestAnEscapedKeyIsTheKeyItSpells() {
	s.Equal(&RepeatedKeyError{Location: "body.name", Earlier: "name"},
		s.check(`{"name":"a","\u006eame":"b"}`, new(named)))
	s.Equal(&RepeatedKeyError{Location: "body.NAME", Earlier: "name"},
		s.check(`{"\u006eame":"a","NAME":"b"}`, new(named)))
}

// encoding/json matches keys with Unicode simple case folding, where the Kelvin sign is a K and the long s is an s.
// Lowercasing would miss the long s: strings.ToLower leaves it as it is.
func (s *CheckSuite) TestKeysEqualUnderUnicodeCaseFoldingAreARepeat() {
	type request struct {
		Kind      string `json:"kind"`
		Assertion string `json:"assertion"`
	}
	s.Equal(&RepeatedKeyError{Location: "body.Kind", Earlier: "kind"}, s.check(`{"kind":"a","Kind":"b"}`, new(request)))
	s.Equal(&RepeatedKeyError{Location: "body.aſſertion", Earlier: "assertion"},
		s.check(`{"assertion":"a","aſſertion":"b"}`, new(request)))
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
	s.Equal(&RepeatedKeyError{Location: "body.A", Earlier: "a"}, s.check(`{"n":1e400,"a":1,"A":2}`, new(struct {
		N json.Number `json:"n"`
		A int         `json:"a"`
	})))
}

func (s *CheckSuite) TestADocumentWithNoObjectHasNoRepeat() {
	for document, into := range map[string]any{
		`[]`: new([]any), `[1,"a",null]`: new([]any), `"name"`: new(string), `null`: new(withMemory), `5`: new(int),
		`{}`: new(withMemory),
	} {
		s.Nil(s.check(document, into), document)
	}
}

// Check is for JSON that decoded already, but text that is not JSON must still end the walk rather than loop on the
// token it cannot read.
func (s *CheckSuite) TestTextThatIsNotJSONHasNoRepeat() {
	for _, text := range []string{`{1:2}`, `{"a":}`, `{"a"`, `[1,`, ``} {
		s.NoError(Check([]byte(text), "body", new(withMemory)), text)
	}
}

func (s *CheckSuite) TestTheMessageNamesTheKeyAndTheKeyItRepeats() {
	s.EqualError(s.check(`{"memory":{"enabled":true,"ENABLED":false}}`, new(withMemory)),
		`body.memory.ENABLED repeats the key "enabled": send each key once`)
}

// A caller picks the keys, so a long one is cut before it goes back in a message.
func (s *CheckSuite) TestALongKeyIsCutInTheMessage() {
	long := strings.Repeat("n", 3*quote.Limit)

	into := reflect.New(reflect.StructOf([]reflect.StructField{
		{Name: "Long", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(`json:"` + long + `"`)},
	})).Interface()

	message := s.check(`{"`+long+`":1,"`+strings.ToUpper(long)+`":2}`, into).Error()

	s.Less(len(message), 3*quote.Limit, message)
	s.Contains(message, "repeats the key")
}

// encoding/json keeps every key of a map, so the caller's own keys in it are both kept and neither is lost.
func (s *CheckSuite) TestTheKeysOfAMapAreNotChecked() {
	var into struct {
		Custom map[string]string `json:"custom"`
	}

	s.Nil(s.check(`{"custom":{"userId":"a","userid":"b"}}`, &into))
	s.Equal(map[string]string{"userId": "a", "userid": "b"}, into.Custom)
}

// An any, a json.RawMessage and a type with its own UnmarshalJSON keep the object as the caller sent it.
func (s *CheckSuite) TestAnObjectNoStructIsFilledFromIsNotChecked() {
	repeated := `{"a":{"x":1},"A":{"x":2}}`
	s.Nil(s.check(repeated, new(any)))
	s.Nil(s.check(`{"custom":`+repeated+`,"raw":`+repeated+`,"own":`+repeated+`}`, new(struct {
		Custom any             `json:"custom"`
		Raw    json.RawMessage `json:"raw"`
		Own    *decodesItself  `json:"own"`
	})))
}

// encoding/json calls the UnmarshalJSON of a field's pointer for a field that is not a pointer too.
func (s *CheckSuite) TestAFieldWhosePointerTypeDecodesItselfIsNotChecked() {
	var into struct {
		Own decodesItself `json:"own"`
	}

	s.Nil(s.check(`{"own":{"enabled":true,"ENABLED":false}}`, &into))
	s.Equal(map[string]any{"enabled": true, "ENABLED": false}, into.Own.keys)
}

func (s *CheckSuite) TestAStructInAMapValueIsChecked() {
	s.Equal(&RepeatedKeyError{Location: "body.tools.t.NAME", Earlier: "name"},
		s.check(`{"tools":{"t":{"name":"a","NAME":"b"}}}`, new(struct {
			Tools map[string]named `json:"tools"`
		})))
}

func (s *CheckSuite) TestAStructInAnArrayIsChecked() {
	s.Equal(&RepeatedKeyError{Location: "body[1].NAME", Earlier: "name"},
		s.check(`[{"name":"a"},{"name":"a","NAME":"b"}]`, new([2]named)))
}

// encoding/json fills the fields of an embedded struct from the keys of the struct around it, so they are followed as
// that struct's own, through a pointer too. The embedded struct's Go name is not a key.
func (s *CheckSuite) TestTheFieldsOfAnEmbeddedStructAreKeysOfTheStructAroundIt() {
	document := `{"other":"a","memory":{"enabled":true,"ENABLED":false}}`
	expected := &RepeatedKeyError{Location: "body.memory.ENABLED", Earlier: "enabled"}
	s.Equal(expected, s.check(document, new(struct {
		Embedded
		Other string `json:"other"`
	})))
	s.Equal(expected, s.check(document, new(struct{ *Embedded })))

	s.Nil(s.check(`{"Embedded":{"name":"a","NAME":"b"}}`, new(struct{ Embedded })))
}

// An embedded struct with a json name is one field under that name, so its fields are not the outer struct's.
func (s *CheckSuite) TestAnEmbeddedStructWithAJSONNameIsAField() {
	type tagged struct {
		Embedded `json:"inner"`
	}

	s.Equal(&RepeatedKeyError{Location: "body.inner.NAME", Earlier: "name"},
		s.check(`{"inner":{"name":"a","NAME":"b"}}`, new(tagged)))
	s.Nil(s.check(`{"memory":{"enabled":true,"ENABLED":false}}`, new(tagged)))
}

// encoding/json fills neither a field tagged "-" nor an unexported one, so no key fills them: not their Go names, nor
// the "-" of the tag.
func (s *CheckSuite) TestAFieldEncodingJSONSkipsIsNotFollowed() {
	var into struct {
		Skipped *memory `json:"-"`
		secret  *memory
	}

	repeated := `{"enabled":true,"ENABLED":false}`
	s.Nil(s.check(`{"Skipped":`+repeated+`,"-":`+repeated+`,"secret":`+repeated+`}`, &into))
	s.Nil(into.Skipped)
	s.Nil(into.secret)
}

// Of two fields with one name, encoding/json fills the shallower one, even when the deeper one is tagged.
func (s *CheckSuite) TestTheShallowerOfTwoFieldsWithOneNameIsFilled() {
	var into struct {
		TaggedMemory
		Memory map[string]bool
	}

	s.Nil(s.check(`{"Memory":{"enabled":true,"ENABLED":false}}`, &into))
	s.Len(into.Memory, 2)
}

// Of two fields with one name at one depth, encoding/json fills the tagged one.
func (s *CheckSuite) TestTheTaggedOfTwoFieldsWithOneNameIsFilled() {
	document := `{"Memory":{"enabled":true,"ENABLED":false}}`
	expected := &RepeatedKeyError{Location: "body.Memory.ENABLED", Earlier: "enabled"}

	s.Equal(expected, s.check(document, new(struct {
		UntaggedMemory
		TaggedMemory
	})))
	s.Equal(expected, s.check(document, new(struct {
		TaggedMemory
		UntaggedMemory
	})))
}

// Of two fields with one name, one depth and the same tagging, encoding/json fills neither. One struct embedded twice
// at one depth makes such a pair too.
func (s *CheckSuite) TestTwoFieldsWithOneNameAtOneDepthAreNotFilled() {
	document := `{"Memory":{"enabled":true,"ENABLED":false}}`
	var pair struct {
		PointerMemory
		UntaggedMemory
	}
	s.Nil(s.check(document, &pair))
	s.Nil(pair.PointerMemory.Memory)

	var twice struct {
		InPointerMemory
		AlsoInPointerMemory
	}
	s.Nil(s.check(document, &twice))
	s.Nil(twice.InPointerMemory.Memory)
}

// encoding/json fills no field from a key that names none, so such a key sent twice changes nothing the request reads.
func (s *CheckSuite) TestAKeyThatFillsNoFieldIsNotARepeat() {
	s.Nil(s.check(`{"name":"a","zzz":1,"ZZZ":2}`, new(named)))
	s.Nil(s.check(`{"name":"a","zzz":1,"zzz":2}`, new(named)))
}

// encoding/json fills each of two fields whose names differ only by case from the key named exactly as it, so those
// two keys fill two fields. A third key in yet another case fills the first of them again.
func (s *CheckSuite) TestKeysThatFillTwoFieldsWhoseNamesDifferOnlyByCaseAreNotARepeat() {
	var into struct {
		Lower string `json:"id"`
		Upper string `json:"ID"`
	}

	s.Nil(s.check(`{"id":"a","ID":"b"}`, &into))
	s.Equal("a", into.Lower)
	s.Equal("b", into.Upper)
	s.Equal(&RepeatedKeyError{Location: "body.Id", Earlier: "id"}, s.check(`{"id":"a","ID":"b","Id":"c"}`, &into))
}

// A struct that embeds a pointer to itself has a field at every depth, and the walk must still end.
func (s *CheckSuite) TestAStructThatEmbedsItselfIsChecked() {
	s.Equal(&RepeatedKeyError{Location: "body.NAME", Earlier: "name"},
		s.check(`{"name":"a","NAME":"b"}`, new(Recursive)))
}

// encoding/json fills a field from a key equal to its name ignoring case, so the walk goes into that field's struct.
func (s *CheckSuite) TestAKeyInAnotherCaseThanItsFieldIsFollowed() {
	s.Equal(&RepeatedKeyError{Location: "body.MEMORY.ENABLED", Earlier: "enabled"},
		s.check(`{"MEMORY":{"enabled":true,"ENABLED":false}}`, new(withMemory)))
}

// encoding/json fills the field named exactly as the key before one whose name only equals it ignoring case.
func (s *CheckSuite) TestAFieldNamedExactlyAsTheKeyIsFilled() {
	var into struct {
		Lower *memory         `json:"memory"`
		Upper map[string]bool `json:"MEMORY"`
	}

	s.Nil(s.check(`{"MEMORY":{"enabled":true,"ENABLED":false}}`, &into))
	s.Len(into.Upper, 2)
}

// A key named exactly as neither of two fields whose names differ only by case fills the first of them.
func (s *CheckSuite) TestAKeyInAThirdCaseIsFollowedIntoTheFirstFieldItEquals() {
	var into struct {
		Lower *memory         `json:"memory"`
		Upper map[string]bool `json:"MEMORY"`
	}

	s.Equal(&RepeatedKeyError{Location: "body.Memory.ENABLED", Earlier: "enabled"},
		s.check(`{"Memory":{"enabled":true,"ENABLED":false}}`, &into))
	s.Nil(into.Upper)
}

// check runs Check on document as decoded into into, which must decode it.
func (s *CheckSuite) check(document string, into any) *RepeatedKeyError {
	s.Require().NoError(json.Unmarshal([]byte(document), into), "the test's document decodes")
	err := Check([]byte(document), "body", into)
	if err == nil {
		return nil
	}
	repeated, ok := errors.AsType[*RepeatedKeyError](err)
	s.Require().True(ok, "%T", err)
	return repeated
}

type memory struct {
	Enabled bool `json:"enabled"`
}

type withMemory struct {
	Memory *memory `json:"memory"`
}

type named struct {
	Name string `json:"name"`
}

type node struct {
	X *node `json:"x"`
	K int   `json:"k"`
}

type Embedded struct {
	Name   string  `json:"name"`
	Memory *memory `json:"memory"`
}

type TaggedMemory struct {
	Memory *memory `json:"Memory"`
}

type PointerMemory struct {
	Memory *memory
}

type InPointerMemory struct{ PointerMemory }

type AlsoInPointerMemory struct{ PointerMemory }

type UntaggedMemory struct {
	Memory map[string]bool
}

// decodesItself is a struct that reads its object with its own UnmarshalJSON, into a map that keeps every key.
type decodesItself struct {
	Enabled bool `json:"enabled"`
	keys    map[string]any
}

func (d *decodesItself) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &d.keys)
}

type Recursive struct {
	*Recursive
	Name string `json:"name"`
}
