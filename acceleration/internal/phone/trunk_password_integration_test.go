//go:build integration

package phone

import (
	"context"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
)

// emptiedPassword attaches the suite's number and then stores its trunk with an empty password,
// as a trunk made while the router read the password from Stream's answer was stored.
func (s *AppsSuite) emptiedPassword() store.StreamTrunk {
	s.sealed()
	_, err := s.service.Attach(s.ctx, Attachment{CustomerID: s.customer, E164: s.e164})
	s.Require().NoError(err)
	trunk := s.trunk()
	trunk, err = s.service.withPassword(s.ctx, trunk, "")
	s.Require().NoError(err)
	group := store.TrunkGroup{CustomerID: s.customer, StreamAppPK: trunk.StreamAppPK, Vendor: s.vendor.vendor}
	s.Require().NoError(s.store.StreamTrunks.InGroup(s.ctx, group, func(_ context.Context, tx *store.TrunkGroupTx) error {
		return tx.UpsertTrunk(trunk)
	}))
	password, err := s.service.trunkPassword(s.ctx, s.trunk())
	s.Require().NoError(err)
	s.Require().Empty(password)
	return trunk
}

func (s *AppsSuite) TestANewTrunkKeepsThePasswordTheRouterSentThoughStreamAnswersWithout() {
	s.sealed()

	line, err := s.lineFor(s.customer, s.e164)

	s.Require().NoError(err)
	sent, _ := s.deployment.TrunkAuth(line.TrunkID)
	s.Require().NotEmpty(sent)
	s.Equal(sent, line.Bridge.Password)
	stored, err := s.service.trunkPassword(s.ctx, s.trunk())
	s.Require().NoError(err)
	s.Equal(sent, stored)
}

func (s *AppsSuite) TestANumberOnATrunkStoredWithNoPasswordGivesTheTrunkANewOne() {
	before := s.emptiedPassword()

	line, err := s.lineFor(s.customer, s.e164)

	s.Require().NoError(err)
	s.Equal(before.ID, line.TrunkID)
	atStream, _ := s.deployment.TrunkAuth(before.ID)
	s.Require().NotEmpty(line.Bridge.Password)
	s.Equal(atStream, line.Bridge.Password, "Stream challenges the vendor for the password the bridge has")
	s.Equal([]string{s.e164}, s.deployment.TrunkNumbers(before.ID), "the update keeps the trunk's numbers")
	bridge, err := s.service.InboundBridge(s.ctx, s.vendor.vendor, s.e164)
	s.Require().NoError(err)
	s.Equal(atStream, bridge.Password, "the new password is stored")
}

func (s *AppsSuite) TestANumberJoiningATrunkStoredWithNoPasswordGivesTheTrunkANewOne() {
	before := s.emptiedPassword()
	second := s.anotherNumber(s.customer, s.vendor.vendor)

	joined, err := s.lineFor(s.customer, second)

	s.Require().NoError(err)
	s.Equal(before.ID, joined.TrunkID)
	atStream, _ := s.deployment.TrunkAuth(before.ID)
	s.Require().NotEmpty(joined.Bridge.Password)
	s.Equal(atStream, joined.Bridge.Password)
	bridge, err := s.service.InboundBridge(s.ctx, s.vendor.vendor, s.e164)
	s.Require().NoError(err)
	s.Equal(atStream, bridge.Password, "the number already on the trunk gets the new password too")
}

// A vendor that cannot send a password has a trunk with none by design: a password there would
// make Stream challenge every call the vendor sends.
func (s *AppsSuite) TestAnAddressOnlyVendorsTrunkLinedAgainOrJoinedStaysWithoutAPassword() {
	vonage := s.vendorOnAnAllowlist()
	s.sealed()
	first, err := s.lineFor(s.customer, vonage.e164)
	s.Require().NoError(err)

	again, err := s.lineFor(s.customer, vonage.e164)
	s.Require().NoError(err)
	joined, err := s.lineFor(s.customer, s.anotherNumber(s.customer, "vonage"))
	s.Require().NoError(err)

	s.Require().Equal(first.TrunkID, joined.TrunkID)
	password, _ := s.deployment.TrunkAuth(first.TrunkID)
	s.Empty(password)
	s.Empty(again.Bridge.Password)
	s.Empty(joined.Bridge.Password)
}
