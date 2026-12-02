//go:build integration

package api

import (
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/appkeys"
	"github.com/GetStream/Vision-Agents/acceleration/internal/appkeys/appkeystest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/siptrunk"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// aSIPTrunkNumber makes a number on a SIP trunk of the suite's app, with its password sealed by a
// service on keys, and answers the number. A second service on failing KMS then takes the
// router's place, as a router does that cannot reach KMS.
func (s *CallStatusSuite) aSIPTrunkNumber(keys *appkeys.Keys) string {
	sealer, err := auth.NewSealer(suiteTrunkKEK)
	s.Require().NoError(err)
	sealing := s.sipTrunkService(sealer, keys)
	password := "neutral-password"
	trunk, err := sealing.CreateSIPTrunk(s.T().Context(), s.customerID(), phone.SIPTrunkSettings{
		Name: "main", Host: "trunk.example.com", Username: "agent", Password: &password, LateOffer: true,
	})
	s.Require().NoError(err)
	number, err := sealing.AddTrunkNumber(s.T().Context(), phone.TrunkNumber{
		Owner: routing.Owner{CustomerID: s.customerID()}, TrunkID: trunk.ID, E164: e164(), Country: "us",
	})
	s.Require().NoError(err)
	return number.E164
}

func (s *CallStatusSuite) sipTrunkService(sealer *auth.Sealer, keys *appkeys.Keys) *phone.Service {
	service, err := phone.NewService(phone.ServiceOptions{
		Registry: s.phoneVendors, Stream: phone.NewStreamFromClient(s.chat.Client), Store: s.store, Gate: s.gate, Sealer: sealer, DataKeys: keys,
		SIPTrunks: siptrunk.New(siptrunk.Options{Logger: slog.New(slog.DiscardHandler)}),
		Logger:    slog.New(slog.DiscardHandler),
	})
	s.Require().NoError(err)
	return service
}

// routerWhereKMSTimesOut is the router's phone service with data keys on a KMS that answers too
// late, as one that cannot reach Cloud KMS does.
func (s *CallStatusSuite) routerWhereKMSTimesOut(kms *appkeystest.KMS) {
	options := appkeystest.Options()
	options.KMSTimeout = time.Nanosecond
	keys, err := appkeys.New(s.store, kms, options)
	s.Require().NoError(err)
	sealer, err := auth.NewSealer(suiteTrunkKEK)
	s.Require().NoError(err)
	configured := s.router.phone
	s.router.phone = s.sipTrunkService(sealer, keys)
	s.T().Cleanup(func() { s.router.phone = configured })
}

// A SIP trunk password under the app's data key that KMS cannot open is a fault the caller can
// try again, like a Stream trunk's, so the call answers 503 with fixed text and no cause.
func (s *CallStatusSuite) TestACallThroughASIPTrunkWhoseKeyKMSCannotReachIsAnswered503WithoutSayingWhy() {
	s.useApp(s.data.createApp())
	kms := appkeystest.NewKMS()
	sealing := appkeystest.Options()
	sealing.Seal = true
	keys, err := appkeys.New(s.store, kms, sealing)
	s.Require().NoError(err)
	from := s.aSIPTrunkNumber(keys)
	s.routerWhereKMSTimesOut(kms)
	kms.Fail(errors.New("kms: projects/p/keyRings/r/cryptoKeys/k: ROUTER_AUTH_APP_KEYS_KMS_KEY timed out"))

	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/calls", PlaceCallRequest{From: from, To: "+15550001111"})

	s.Equal(http.StatusServiceUnavailable, status, string(payload))
	s.Contains(string(payload), errTrunkKeyUnavailable.Message)
	for _, hidden := range []string{"keyRings", "cryptoKeys", "ROUTER_AUTH_APP_KEYS_KMS_KEY", "timed out", "neutral-password"} {
		s.NotContains(string(payload), hidden)
	}
}

// A password under the router's own key that does not open is no fault of KMS, so a call answers
// as it did before data keys: a 500, which a second try does not change.
func (s *CallStatusSuite) TestACallThroughASIPTrunkWhosePasswordTheRoutersKeyCannotOpenStaysA500() {
	s.useApp(s.data.createApp())
	from := s.aSIPTrunkNumber(nil)
	_, err := s.store.GlobalDB().NewUpdate().Model((*store.SIPTrunk)(nil)).
		Set("password_sealed = ?", []byte("neutral-bytes-that-do-not-open")).
		Where("customer_id = ?", s.customerID()).Exec(s.T().Context())
	s.Require().NoError(err)
	s.routerWhereKMSTimesOut(appkeystest.NewKMS())

	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/calls", PlaceCallRequest{From: from, To: "+15550001111"})

	s.Equal(http.StatusInternalServerError, status, string(payload))
	s.NotContains(string(payload), errTrunkKeyUnavailable.Message)
}
