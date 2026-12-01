package apierr

// Each expected value is written out, so a message, code or type that changes here shows as a failed test.
func (s *APIErrSuite) TestEverySharedFailureKeepsItsTypeCodeAndMessage() {
	for failure, want := range map[APIError]APIError{
		ErrMissingCustomer: {Type: "authentication", Code: "missing_customer", Message: "the X-Customer-Id header is required"},
		ErrNoConfigs:       {Type: "invalid_request", Code: "not_configured", Message: "agent configs are not available: no database configured"},
		ErrUnknownConfig:   {Type: "not_found", Code: "agent_config_not_found", Message: "no such agent config"},
		ErrNoSessions:      {Type: "invalid_request", Code: "not_configured", Message: "this deployment does not run sessions"},
		ErrUnknownSession:  {Type: "not_found", Code: "session_not_found", Message: "no such session"},
		ErrTeamsUnreadable: {Type: "unavailable", Code: "unavailable", Message: "could not read the user's teams from Stream; try again shortly"},
		ErrNoChorusASR: {Type: "invalid_request", Code: "not_configured", Message: "floor_control: this router does not take " +
			"stream/chorus-asr: leave floor_control out, send {}, or name flow-controller"},
		ErrEndOfTurn: {Type: "invalid_request", Code: "invalid_request", Message: "end_of_turn is no longer read: send floor_control: " +
			"{model: stream/chorus-asr, max_wait_ms: N}, where max_wait_ms is how long a caller may wait once they stop"},
		ErrCallWithoutVoice: {Type: "invalid_request", Code: "invalid_request", Message: "call needs start_voice: a session held in writing is on no call"},
		ErrCallWithPhone: {Type: "invalid_request", Code: "invalid_request", Message: "call cannot be given with phone: " +
			"a phone session is on its own call, agent:<session id>"},
		ErrCallInAnotherApp: {Type: "invalid_request", Code: "invalid_request", Message: "the call is in another Stream app than the one this session acts in"},
		ErrCallInSharedApp: {Type: "permission", Code: "forbidden", Message: "call can be named only by a session that acts in the customer's own " +
			"Stream app: this one acts in an app shared with other customers, whose calls are not this customer's to join"},
		ErrProviderKeyUnavailable: {Type: "unavailable", Code: "unavailable", Message: "Your provider key for this model could not be read because the key " +
			"that protects it is unavailable. Nothing was sent to the provider. Try again in a few minutes."},
		ErrCallUnchecked: {Type: "unavailable", Code: "unavailable", Message: "could not tell whose call that session id is, try again"},
		ErrNoMemory:      {Type: "invalid_request", Code: "not_configured", Message: "memory is not available: no memory provider configured"},
	} {
		s.Equal(want, failure)
	}
}
