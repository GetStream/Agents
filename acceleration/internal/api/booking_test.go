//go:build integration

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/auth"
	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/dlc"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/telnyx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/vendors"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// BookingSuite runs the router with ROUTER_LIMITS_MODE=off and the real usage service: a
// purchase still books its price out of the organization's credit first.
type BookingSuite struct {
	RouterSuite
}

func TestBookingSuite(t *testing.T) {
	runSuite(t, new(BookingSuite))
}

func (s *BookingSuite) SetupSuite() {
	buysAtAnUnreachableTelnyx(&s.RouterSuite)
	s.RouterSuite.SetupSuite()
}

// buysAtAnUnreachableTelnyx runs the router with ROUTER_LIMITS_MODE=off and a telnyx that
// cannot be reached, so a purchase that gets past every check fails at the vendor.
func buysAtAnUnreachableTelnyx(s *RouterSuite) {
	s.limited, s.limitsMode = true, config.LimitsOff
	phones, err := phone.DefaultConfig()
	s.Require().NoError(err)
	for i, vendor := range phones.Vendors {
		if vendor.Vendor == "telnyx" {
			phones.Vendors[i].Credentials = nil
		}
	}
	registry := vendors.Registry(phones)
	registry.Register("telnyx", func() (phone.Provider, error) {
		return telnyx.New(telnyx.Options{APIKey: "k", BaseURL: unreachableVendor})
	})
	s.phoneVendors = registry
}

func (s *BookingSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *BookingSuite) TestANumberIsNotBoughtWithNoCreditEvenWithLimitsOff() {
	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/numbers",
		BuyNumberRequest{Vendor: "telnyx", E164: "+15125551234"})

	s.Require().Equal(http.StatusPaymentRequired, status, string(payload))
	s.Contains(string(payload), codeInsufficientCredits)
	s.Contains(string(payload), "add credit first")
}

func (s *BookingSuite) TestANumberIsNotBoughtOnTrialCredit() {
	s.usage.Trial(s.T(), s.app.organization.ID, 5_000_000)

	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/numbers",
		BuyNumberRequest{Vendor: "telnyx", E164: "+15125551234"})

	s.Require().Equal(http.StatusPaymentRequired, status, string(payload))
	s.Contains(string(payload), codeTopUpRequired)
}

func (s *BookingSuite) TestANumberWithCreditIsAskedOfTheVendor() {
	s.usage.Credit(s.T(), s.app.organization.ID, 5_000_000)

	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/numbers",
		BuyNumberRequest{Vendor: "telnyx", E164: "+15125551234"})

	s.NotEqual(http.StatusPaymentRequired, status, "the vendor, not the credit, answers: %s", payload)
}

// ProxiedBookingSuite buys behind Stream's proxy, which carries organization_kyc in its
// proxy-signed JWT: the router must carry it to the phone service. A missing claim fails
// closed to "not-verified" (tested in internal/auth.TestTheProxyNamesKYC).
type ProxiedBookingSuite struct {
	RouterSuite
}

func TestProxiedBookingSuite(t *testing.T) {
	proxied := new(ProxiedBookingSuite)
	proxied.proxied = true
	runSuite(t, proxied)
}

func (s *ProxiedBookingSuite) SetupSuite() {
	buysAtAnUnreachableTelnyx(&s.RouterSuite)
	s.RouterSuite.SetupSuite()
}

func (s *ProxiedBookingSuite) SetupTest() {
	s.useApp(s.data.createApp())
}

func (s *ProxiedBookingSuite) TestAnOrganizationThatIsNotVerifiedIsRefused() {
	s.usage.Credit(s.T(), s.app.organization.ID, 5_000_000)

	status, payload := s.proxiedBackend(auth.KYCNotVerified).call(http.MethodPost, "/v1/phone/numbers",
		BuyNumberRequest{Vendor: "telnyx", E164: "+15125551234"})

	s.Require().Equal(http.StatusForbidden, status, string(payload))
	s.Contains(string(payload), codeVerificationRequired)
}

func (s *ProxiedBookingSuite) TestAVerifiedOrganizationIsAskedOfTheVendor() {
	s.usage.Credit(s.T(), s.app.organization.ID, 5_000_000)

	status, payload := s.proxiedBackend(auth.KYCVerified).call(http.MethodPost, "/v1/phone/numbers",
		BuyNumberRequest{Vendor: "telnyx", E164: "+15125551234"})

	s.Require().Equal(http.StatusServiceUnavailable, status, "the vendor, not a check, answers: %s", payload)
	s.Contains(string(payload), codePhoneVendorFailed)
}

// proxiedBackend is the app's backend as the proxy names it, with the organization's KYC.
func (s *ProxiedBookingSuite) proxiedBackend(kyc string) *testClient {
	tok := s.proxiedToken(auth.TokenClaims{
		Kind:            auth.KindServer,
		OrganizationID:  s.app.organization.ID,
		AppID:           s.customerID(),
		APIKey:          s.app.key,
		OrganizationKYC: kyc,
	})
	return &testClient{
		suite:  &s.RouterSuite,
		header: http.Header{"Authorization": {"Bearer " + tok}},
		kind:   server,
		token:  tok,
	}
}

// DLCBookingSuite registers for 10DLC with ROUTER_LIMITS_MODE=off and the real usage service:
// the brand's and campaign's fees are booked before they are registered.
type DLCBookingSuite struct {
	dlcRegistration
}

func TestDLCBookingSuite(t *testing.T) {
	runSuite(t, new(DLCBookingSuite))
}

func (s *DLCBookingSuite) SetupSuite() {
	s.limited, s.limitsMode = true, config.LimitsOff
	s.dlcRegistration.SetupSuite()
}

func (s *DLCBookingSuite) TestAUseCaseWhoseFeesTheCreditDoesNotCoverIsNotSubmitted() {
	s.completeProfile()
	var created UseCase
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/phone/use-cases", completeUseCase("support"), &created))

	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/use-cases/"+created.Id+"/submit", nil)

	s.Require().Equal(http.StatusPaymentRequired, status, string(payload))
	s.Contains(string(payload), codeInsufficientCredits)
}

func (s *DLCBookingSuite) TestAUseCaseIsNotSubmittedOnTrialCredit() {
	s.usage.Trial(s.T(), s.app.organization.ID, 100_000_000)
	s.completeProfile()
	var created UseCase
	s.Require().Equal(http.StatusCreated, s.serverClient.do(http.MethodPost, "/v1/phone/use-cases", completeUseCase("support"), &created))

	status, payload := s.serverClient.call(http.MethodPost, "/v1/phone/use-cases/"+created.Id+"/submit", nil)

	s.Require().Equal(http.StatusPaymentRequired, status, string(payload))
	s.Contains(string(payload), codeTopUpRequired)
}

func (s *DLCBookingSuite) TestAUseCaseWhoseFeesAreCoveredIsRegisteredAndBilled() {
	s.usage.Credit(s.T(), s.app.organization.ID, 100_000_000)
	sent := s.submitted()

	status, reviewed := s.review(sent.Id, dlc.Approve, "")

	s.Require().Equal(http.StatusOK, status)
	s.NotNil(reviewed.VendorCampaignId)
	s.Require().Eventually(func() bool {
		var billed int
		s.Require().NoError(s.store.ShardDB().NewSelect().Model((*store.Request)(nil)).ColumnExpr("count(*)").
			Where("customer_id = ?", s.customerID()).Where("model IN (?)", bun.In([]string{dlc.ModelBrand, dlc.ModelCampaign})).
			Scan(context.Background(), &billed))
		return billed == 2
	}, settleFor, 50*time.Millisecond, "the brand and the campaign were billed")
}
