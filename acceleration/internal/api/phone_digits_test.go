//go:build integration

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/GetStream/Vision-Agents/acceleration/internal/conversation/chattest"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/telnyx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/vendors"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// PhoneDigitsSuite is pressing digits on a placed call. Telnyx is the real provider, pointed
// at a server here that keeps every request it is sent.
type PhoneDigitsSuite struct {
	RouterSuite
	telnyx *httptest.Server
	mu     sync.Mutex
	// pressed is the path of every request Telnyx was sent.
	pressed []string
}

func TestPhoneDigitsSuite(t *testing.T) {
	runSuite(t, new(PhoneDigitsSuite))
}

func (s *PhoneDigitsSuite) SetupSuite() {
	s.telnyx = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.pressed = append(s.pressed, r.URL.Path)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"result":"ok"}}`))
	}))
	s.T().Cleanup(s.telnyx.Close)
	config, err := phone.DefaultConfig()
	s.Require().NoError(err)
	for i, vendor := range config.Vendors {
		if vendor.Vendor == "telnyx" {
			config.Vendors[i].Credentials = nil
		}
	}
	registry := vendors.Registry(config)
	registry.Register("telnyx", func() (phone.Provider, error) {
		return telnyx.New(telnyx.Options{APIKey: "k", BaseURL: s.telnyx.URL})
	})
	s.phoneVendors = registry
	s.phoneOnChat = true
	s.RouterSuite.SetupSuite()
}

func (s *PhoneDigitsSuite) SetupTest() {
	s.useFixture("standard")
}

// placedBy opens the leg of a Telnyx call customerID placed and returns its vendor call id.
func (s *PhoneDigitsSuite) placedBy(customerID string) string {
	vendorCallID := "v3:" + s.utils.uuid()
	_, err := s.store.CallLegs.Open(context.Background(), &store.CallLeg{
		CustomerID: customerID, CallType: "default", CallID: s.utils.uuid(),
		Vendor: "telnyx", VendorCallID: vendorCallID, Direction: store.Outbound,
		LocalNumber: s.utils.number(), RemoteNumber: s.utils.number(),
	})
	s.Require().NoError(err)
	return vendorCallID
}

func (s *PhoneDigitsSuite) press(vendorCallID string) (int, string) {
	return s.pressAt("telnyx", vendorCallID)
}

func (s *PhoneDigitsSuite) pressAt(vendor, vendorCallID string) (int, string) {
	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/calls/"+vendorCallID+"/digits",
		PressDigitsRequest{Vendor: vendor, Digits: "12"})
	return status, string(payload)
}

func (s *PhoneDigitsSuite) sentFor(vendorCallID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var sent []string
	for _, path := range s.pressed {
		if path == "/v2/calls/"+vendorCallID+"/actions/send_dtmf" {
			sent = append(sent, path)
		}
	}
	return sent
}

func (s *PhoneDigitsSuite) TestDigitsArePressedOnTheCustomersOwnCall() {
	vendorCallID := s.placedBy(s.customerID())

	status, payload := s.press(vendorCallID)

	s.Equal(http.StatusNoContent, status, payload)
	s.Len(s.sentFor(vendorCallID), 1)
}

// The SDK helpers know a call they placed by its vendor call id alone.
func (s *PhoneDigitsSuite) TestDigitsArePressedOnTheCustomersOwnCallNamedWithoutItsVendor() {
	vendorCallID := s.placedBy(s.customerID())

	status, payload := s.pressAt("", vendorCallID)

	s.Equal(http.StatusNoContent, status, payload)
	s.Len(s.sentFor(vendorCallID), 1)
}

func (s *PhoneDigitsSuite) TestDigitsNamingAnotherVendorAreNotFoundAndNeverSent() {
	vendorCallID := s.placedBy(s.customerID())

	status, payload := s.pressAt("twilio", vendorCallID)

	s.Equal(http.StatusNotFound, status, payload)
	s.Empty(s.sentFor(vendorCallID))
}

func (s *PhoneDigitsSuite) TestDigitsOnAnotherCustomersCallAreNotFoundAndNeverSent() {
	vendorCallID := s.placedBy(s.utils.uuid())

	status, payload := s.press(vendorCallID)

	s.Equal(http.StatusNotFound, status, payload)
	s.Empty(s.sentFor(vendorCallID))
}

func (s *PhoneDigitsSuite) TestAnotherCustomersCallIsAnsweredAsIfItDidNotExist() {
	placed, unknownID := s.placedBy(s.utils.uuid()), "v3:"+s.utils.uuid()
	_, foreign := s.press(placed)
	_, unknown := s.press(unknownID)

	s.Equal(s.errorOf(strings.ReplaceAll(unknown, unknownID, placed)), s.errorOf(foreign))
}

// errorOf is the error envelope of payload, without the timing every answer carries.
func (s *PhoneDigitsSuite) errorOf(payload string) map[string]any {
	var answer struct {
		Error map[string]any `json:"error"`
	}
	s.Require().NoError(json.Unmarshal([]byte(payload), &answer))
	s.Require().NotEmpty(answer.Error)
	return answer.Error
}

func (s *PhoneDigitsSuite) TestDigitsOnAnUnknownCallAreNotFoundAndNeverSent() {
	vendorCallID := "v3:" + s.utils.uuid()

	status, payload := s.press(vendorCallID)

	s.Equal(http.StatusNotFound, status, payload)
	s.Empty(s.sentFor(vendorCallID))
}

// A Twilio leg is pressed at on its phone's participant in the Stream call, so a press while
// the phone has not joined yet is a 409 the caller can try again after the answer.
func (s *PhoneDigitsSuite) TestAPressBeforeThePhoneJoinedIsAConflict() {
	vendorCallID := "CA" + s.utils.uuid()
	_, err := s.store.CallLegs.Open(context.Background(), &store.CallLeg{
		CustomerID: s.customerID(), CallType: "default", CallID: s.utils.uuid(),
		Vendor: "twilio", VendorCallID: vendorCallID, Direction: store.Outbound,
		LocalNumber: s.utils.number(), RemoteNumber: s.utils.number(),
	})
	s.Require().NoError(err)

	status, payload := s.pressAt("", vendorCallID)

	s.Equal(http.StatusConflict, status, payload)
	s.Contains(payload, `"code":"conflict"`)
	s.Contains(payload, "has not joined the call yet")
}

// Stream SIP refusing a press for now (the phone cannot be reached, code 147, or too many keys wait) is a
// 503 the caller can send again, and a 403 (the press is not on for this call) is not
// configured. Neither answer names the digits.
func (s *PhoneDigitsSuite) TestStreamSIPRefusingAPressIsAnsweredByWhatTheCallerCanDo() {
	for name, want := range map[string]struct {
		refusal chattest.Refusal
		status  int
		code    string
	}{
		"queue full":    {chattest.Refusal{Status: http.StatusTooManyRequests, Code: 9, Message: "busy"}, http.StatusServiceUnavailable, `"code":"unavailable"`},
		"not reachable": {chattest.Refusal{Status: http.StatusBadRequest, Code: 147, Message: "not reachable"}, http.StatusServiceUnavailable, `"code":"unavailable"`},
		"not available": {chattest.Refusal{Status: http.StatusForbidden, Code: 17, Message: "not available"}, http.StatusBadRequest, `"code":"not_configured"`},
	} {
		vendorCallID, session, callID := "CA"+s.utils.uuid(), "phone-"+s.utils.uuid(), s.utils.uuid()
		_, err := s.store.CallLegs.Open(context.Background(), &store.CallLeg{
			CustomerID: s.customerID(), CallType: "default", CallID: callID,
			Vendor: "twilio", VendorCallID: vendorCallID, Direction: store.Outbound,
			LocalNumber: s.utils.number(), RemoteNumber: s.utils.number(), ParticipantSession: session,
		})
		s.Require().NoError(err)
		s.chat.PutCallParticipants("default", callID, chattest.Participant{UserID: "sip-+15125550123", UserSessionID: session})
		s.chat.RefuseWith(http.MethodPost, "/sip_dtmf", want.refusal)

		got, payload := s.serverClient.call(http.MethodPost, "/v1/phone/calls/"+vendorCallID+"/digits",
			PressDigitsRequest{Digits: "90718"})

		s.Equal(want.status, got, name)
		s.Contains(string(payload), want.code, name)
		s.NotContains(string(payload), "90718", name)
		s.chat.Heal(http.MethodPost, "/sip_dtmf")
	}
}
