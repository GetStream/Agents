//go:build integration

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	simulationpayload "github.com/GetStream/Vision-Agents/acceleration/internal/api/simulations/payload"
)

// RepeatedKeysSuite covers a request body with two keys that fill one field, such as name and NAME. encoding/json fills
// the field from the last of them while the schema check reads only the one spelled as in the schema, so the body is
// refused before either reads it.
type RepeatedKeysSuite struct {
	RouterSuite
}

func TestRepeatedKeysSuite(t *testing.T) {
	runSuite(t, new(RepeatedKeysSuite))
}

func (s *RepeatedKeysSuite) SetupTest() {
	s.useFixture("standard")
}

func (s *RepeatedKeysSuite) TestASimulationSendingItsNameAgainInAnotherCaseIsRefusedAndNotStored() {
	name := "orders-" + s.utils.uuid()

	status, body := s.serverClient.call(http.MethodPost, "/v1/agents/simulations",
		s.simulationBody(fmt.Sprintf(`"name":%q,"NAME":"   "`, name)))

	s.refusedFor(status, body, `body.NAME repeats the key \"name\": send each key once`)
	s.Empty(s.simulationsNamed(name), "a refused simulation is not stored")
}

func (s *RepeatedKeysSuite) TestASimulationSendingItsNameTwiceInTheSameCaseIsRefused() {
	status, body := s.serverClient.call(http.MethodPost, "/v1/agents/simulations",
		s.simulationBody(`"name":"orders-a","name":"orders-b"`))

	s.refusedFor(status, body, `body.name repeats the key \"name\"`)
}

// encoding/json takes a long s for an s, so the assertion sent after this key would fill the same field.
func (s *RepeatedKeysSuite) TestAKeyThatOnlyUnicodeCaseFoldingMakesEqualIsRefused() {
	status, body := s.serverClient.call(http.MethodPost, "/v1/agents/simulations",
		s.simulationBody(`"name":"orders-`+s.utils.uuid()+`","aſſertion":"   "`))

	s.refusedFor(status, body, "body.assertion repeats the key \\\"a\u017f\u017fertion\\\"")
}

func (s *RepeatedKeysSuite) TestASessionSendingAMemoryKeyAgainInAnotherCaseIsRefused() {
	status, body := s.client.call(http.MethodPost, "/v1/agents/sessions", `{"memory":{"enabled":true,"ENABLED":false}}`)

	s.refusedFor(status, body, `body.memory.ENABLED repeats the key \"enabled\"`)
}

// Huma reads every JSON media type, and a body with no media type, with the same format.
func (s *RepeatedKeysSuite) TestABodyOfAnyJSONMediaTypeIsChecked() {
	for _, contentType := range []string{"application/json; charset=utf-8", "application/merge-patch+json", ""} {
		request, err := http.NewRequest(http.MethodPost, s.serverClient.requestURL(s.serverClient.base(), "/v1/agents/simulations"),
			strings.NewReader(s.simulationBody(`"name":"orders-a","NAME":"orders-b"`)))
		s.Require().NoError(err)
		request.Header = s.serverClient.header.Clone()
		request.Header.Set("Content-Type", contentType)
		response, err := s.server.Client().Do(request)
		s.Require().NoError(err)
		body, err := readAll(response)
		s.Require().NoError(response.Body.Close())
		s.Require().NoError(err)

		s.refusedFor(response.StatusCode, body, `body.NAME repeats the key \"name\"`)
	}
}

// A key of a tag is not a key of the simulation around it, and the keys of two sibling objects are not each other's.
func (s *RepeatedKeysSuite) TestTheSameKeyInAnotherObjectIsNotARepeat() {
	name := "orders-" + s.utils.uuid()
	status, body := s.serverClient.call(http.MethodPost, "/v1/agents/simulations",
		s.simulationBody(fmt.Sprintf(`"name":%q,"tags":{"NAME":"x","Name2":"y"}`, name)))
	s.Equal(http.StatusCreated, status, string(body))

	status, body = s.client.call(http.MethodPost, "/v1/agents/sessions",
		`{"custom":{"Enabled":"x"},"memory":{"enabled":true}}`)
	s.Equal(http.StatusCreated, status, string(body))
}

// The router accepts keys the schema does not name, and encoding/json fills no field from them, so sending one twice
// changes nothing the router reads.
func (s *RepeatedKeysSuite) TestAKeyThatFillsNoFieldMaySendItTwice() {
	status, body := s.serverClient.call(http.MethodPost, "/v1/agents/simulations",
		s.simulationBody(fmt.Sprintf(`"name":%q,"zzz":1,"ZZZ":2`, "orders-"+s.utils.uuid())))
	s.Equal(http.StatusCreated, status, string(body))

	status, body = s.client.call(http.MethodPost, "/v1/agents/sessions", `{"memory":{"enabled":true,"note":1,"NOTE":2}}`)
	s.Equal(http.StatusCreated, status, string(body))
}

// custom is a map the caller fills with keys of its own, and encoding/json keeps each of them, so none is a repeat.
func (s *RepeatedKeysSuite) TestTheKeysOfAMapTheCallerFillsAreKeptAsSent() {
	status, body := s.client.call(http.MethodPost, "/v1/agents/sessions", `{"custom":{"userId":"a","userid":"b"}}`)
	s.Require().Equal(http.StatusCreated, status, string(body))

	var created struct {
		Custom map[string]any `json:"custom"`
	}
	s.Require().NoError(json.Unmarshal(body, &created))
	s.Equal(map[string]any{"userId": "a", "userid": "b"}, created.Custom)
}

// Each message of history fills a struct, so a message that sends a key twice is refused where it is in the list.
func (s *RepeatedKeysSuite) TestAMessageInHistorySendingAKeyAgainIsRefused() {
	status, body := s.client.call(http.MethodPost, "/v1/agents/sessions",
		`{"history":[{"role":"user","text":"hi"},{"role":"user","text":"hi","TEXT":"   "}]}`)

	s.refusedFor(status, body, `body.history[1].TEXT repeats the key \"text\"`)
}

// simulationBody is a simulation the router would store, with fields in place of its name.
func (s *RepeatedKeysSuite) simulationBody(fields string) string {
	return fmt.Sprintf(`{%s,"config_id":%q,"scenario":"order a pizza","assertion":"was one ordered?"}`,
		fields, s.data.createAgentConfig().Id)
}

func (s *RepeatedKeysSuite) refusedFor(status int, body []byte, message string) {
	s.Equal(http.StatusBadRequest, status, string(body))
	s.Contains(string(body), `"code":"validation_failed"`)
	s.Contains(string(body), message)
}

func (s *RepeatedKeysSuite) simulationsNamed(name string) []simulationpayload.Simulation {
	var listed []simulationpayload.Simulation
	s.Require().Equal(http.StatusOK, s.serverClient.do(http.MethodGet, "/v1/agents/simulations", nil, &listed))
	var named []simulationpayload.Simulation
	for _, simulation := range listed {
		if simulation.Name == name {
			named = append(named, simulation)
		}
	}
	return named
}
