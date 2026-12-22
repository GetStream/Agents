//go:build integration

package session

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"

	"github.com/GetStream/Vision-Agents/acceleration/internal/phone"
	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

// The stored number decides the vendor of a call the router may read, for the session's own
// customer: a session that names a vendor that reports is still read when the customer's number
// is on its own SIP trunk.
func (s *SessionSuite) TestTheStoredNumbersVendorDecidesWhetherTheRouterReadsTheCall() {
	dsn := os.Getenv("ROUTER_POSTGRES_DSN")
	if dsn == "" {
		s.T().Skip("ROUTER_POSTGRES_DSN is not set")
	}
	db, err := store.Open(testenv.Database(dsn, "voicemail_reader"))
	s.Require().NoError(err)
	s.T().Cleanup(func() { s.Require().NoError(db.Close()) })
	s.Require().NoError(migrateSharedOnce(s.ctx, db))
	number := fmt.Sprintf("+1555%07d", rand.IntN(10_000_000))
	s.Require().NoError(db.PhoneNumbers.Insert(s.ctx, &store.PhoneNumber{E164: number, Vendor: phone.SIPTrunkVendor, CustomerID: "acme"}))

	config, err := phone.DefaultConfig()
	s.Require().NoError(err)
	for i := range config.Vendors {
		if config.Vendors[i].Vendor == "telnyx" {
			config.Vendors[i].Credentials = nil
		}
	}
	registry := phone.NewRegistry(config)
	registry.Register("telnyx", func() (phone.Provider, error) { return reporting{}, nil })
	s.phones, err = phone.NewService(phone.ServiceOptions{Registry: registry, Store: db, Logger: slog.New(slog.DiscardHandler)})
	s.Require().NoError(err)
	s.who = &whoModel{answer: "machine"}
	s.manages()
	spec := leavesVoicemail(machineMessage)
	spec.Phone.Vendor = "telnyx"
	spec.Phone.Number = number
	created := s.rings(spec, caller)
	s.settles(created)

	s.callerSays(greeting)

	s.endedForVoicemail(created)
	s.Require().Len(s.who.questions(), 1, "the router did not read a call from a number on the customer's own trunk")
}
