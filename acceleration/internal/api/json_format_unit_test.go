package api

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/jsonkeys"
)

// JSONFormatSuite covers the JSON format Huma reads request bodies with (jsonFormat).
type JSONFormatSuite struct {
	suite.Suite
}

func TestJSONFormatSuite(t *testing.T) {
	suite.Run(t, new(JSONFormatSuite))
}

// Defect: a body whose field has the wrong type handed to the handler as a zero value.
func (s *JSONFormatSuite) TestABodyThatDoesNotDecodeIntoTheRequestIsRefused() {
	var request struct {
		Name string `json:"name"`
	}

	err := jsonFormat.Unmarshal([]byte(`{"name":5}`), &request)

	_, mismatch := errors.AsType[*json.UnmarshalTypeError](err)
	s.True(mismatch, "%v", err)
}

// Defect: a repeat refused at the schema check's decode, which Huma answers as a body that does not parse.
func (s *JSONFormatSuite) TestTheDecodeForTheSchemaCheckLeavesARepeatToTheNextDecode() {
	var forSchema any
	s.Require().NoError(jsonFormat.Unmarshal([]byte(`{"name":"a","NAME":"b"}`), &forSchema))
	s.Equal(map[string]any{"name": "a", "NAME": "b"}, forSchema)

	var request struct {
		Name string `json:"name"`
	}
	err := jsonFormat.Unmarshal([]byte(`{"name":"a","NAME":"b"}`), &request)
	_, repeated := errors.AsType[*jsonkeys.RepeatedKeyError](err)
	s.True(repeated)
}
