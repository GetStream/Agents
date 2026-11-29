package api

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/resolver"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// CredentialAdviceSuite covers which resolver errors a validate answers in their own words.
type CredentialAdviceSuite struct {
	suite.Suite
}

func TestCredentialAdviceSuite(t *testing.T) {
	suite.Run(t, new(CredentialAdviceSuite))
}

// Defect: a store error or a missing scheme is kept as the answer, so a caller reads the router's
// tables; or a reconnect or a renewal that failed for now is hidden, so the caller loses the advice.
func (s *CredentialAdviceSuite) TestOnlyAReconnectOrALaterRenewalIsKeptAsTheAnswer() {
	cases := map[string]struct {
		err    error
		advice bool
	}{
		"needs a reconnect":      {fmt.Errorf("%w: it is needs_reauthorization", resolver.ErrNotConnected), true},
		"renewal failed for now": {fmt.Errorf("%w: provider said 503", resolver.ErrTemporarilyUnavailable), true},
		"no definition":          {fmt.Errorf("%w: connector revision 99", store.ErrNoConnectorDefinition), false},
		"unregistered scheme":    {fmt.Errorf("%w: %q", store.ErrUnregisteredScheme, "x"), false},
		"unknown error":          {errors.New("pq: connection refused"), false},
	}
	for name, c := range cases {
		s.Equal(c.advice, credentialAdvice(c.err), name)
	}
}
