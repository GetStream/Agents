//go:build integration

package storetest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/store"
	"github.com/GetStream/Vision-Agents/acceleration/internal/testenv"
)

var seedTimestamp = time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

// SeedData holds the immutable baseline records pre-loaded once into a SeededDatabase template.
//
// Tests using SeededSuite may read these records and attach new test-owned child rows
// (sessions, requests, API keys, etc.) to them without re-creating organizations, apps, agent
// configs, or users in every test. Modifying, deleting, or truncating any seeded row in
// Postgres is rejected by database triggers installed by testenv.FreezeSeedRows.
type SeedData struct {
	Org        store.Organization
	OtherOrg   store.Organization
	App        store.App
	OtherApp   store.App
	VoiceAgent store.AgentConfig
	TextAgent  store.AgentConfig
	User       store.User
	OtherUser  store.User
}

// DefaultSeed returns a fresh deep copy of the deterministic baseline seed dataset baked into
// SeededDatabase templates. Callers may safely inspect or copy fields from the returned value
// without affecting any other test or worker.
func DefaultSeed() SeedData {
	org := store.Organization{
		ID:        "00000000000000000000000000000001",
		Name:      "seed-org",
		CreatedAt: seedTimestamp,
	}
	otherOrg := store.Organization{
		ID:        "00000000000000000000000000000002",
		Name:      "seed-other-org",
		CreatedAt: seedTimestamp,
	}
	app := store.App{
		ID:             "00000000000000000000000000000011",
		OrganizationID: org.ID,
		Name:           "seed-app",
		CreatedAt:      seedTimestamp,
	}
	otherApp := store.App{
		ID:             "00000000000000000000000000000012",
		OrganizationID: otherOrg.ID,
		Name:           "seed-other-app",
		CreatedAt:      seedTimestamp,
	}
	voiceAgent := store.AgentConfig{
		ID:           "00000000000000000000000000000101",
		CustomerID:   app.ID,
		Name:         "seed-voice-agent",
		Mode:         store.AgentModeVoice,
		Region:       "us",
		GreetingMode: store.GreetingExact,
		Video:        store.AgentVideo{MaxFrames: 1},
		Instructions: "Be concise.",
		Harness:      "default",
		CreatedAt:    seedTimestamp,
		UpdatedAt:    seedTimestamp,
	}
	textAgent := store.AgentConfig{
		ID:           "00000000000000000000000000000102",
		CustomerID:   app.ID,
		Name:         "seed-text-agent",
		Mode:         store.AgentModeText,
		Region:       "us",
		GreetingMode: store.GreetingExact,
		Video:        store.AgentVideo{MaxFrames: 1},
		Instructions: "Answer in writing.",
		Harness:      "default",
		CreatedAt:    seedTimestamp,
		UpdatedAt:    seedTimestamp,
	}
	user := store.User{
		CustomerID: app.ID,
		ID:         "seed-user-1",
		Kind:       store.UserKindAuthenticated,
		Name:       "Seed User",
		CreatedAt:  seedTimestamp,
	}
	otherUser := store.User{
		CustomerID: otherApp.ID,
		ID:         "seed-user-2",
		Kind:       store.UserKindAuthenticated,
		Name:       "Other Seed User",
		CreatedAt:  seedTimestamp,
	}
	return SeedData{
		Org:        org,
		OtherOrg:   otherOrg,
		App:        app,
		OtherApp:   otherApp,
		VoiceAgent: voiceAgent,
		TextAgent:  textAgent,
		User:       user,
		OtherUser:  otherUser,
	}
}

var (
	seedHashOnce sync.Once
	seedHashVal  string
)

func seedHash() string {
	seedHashOnce.Do(func() {
		raw, err := json.Marshal(DefaultSeed())
		if err != nil {
			panic(fmt.Sprintf("storetest: marshal DefaultSeed: %v", err))
		}
		sum := sha256.Sum256(raw)
		seedHashVal = hex.EncodeToString(sum[:4])
	})
	return seedHashVal
}

func insertSeedData(ctx context.Context, db *store.Store, seed SeedData) error {
	orgs := []*store.Organization{&seed.Org, &seed.OtherOrg}
	for _, org := range orgs {
		if err := org.Validate(); err != nil {
			return fmt.Errorf("storetest: invalid seed org %q: %w", org.ID, err)
		}
		if _, err := db.GlobalDB().NewInsert().Model(org).Exec(ctx); err != nil {
			return fmt.Errorf("storetest: insert seed org %q: %w", org.ID, err)
		}
	}

	apps := []*store.App{&seed.App, &seed.OtherApp}
	for _, app := range apps {
		if err := app.Validate(); err != nil {
			return fmt.Errorf("storetest: invalid seed app %q: %w", app.ID, err)
		}
		if _, err := db.GlobalDB().NewInsert().Model(app).Exec(ctx); err != nil {
			return fmt.Errorf("storetest: insert seed app %q: %w", app.ID, err)
		}
		membership := &store.AppOrganization{
			AppID:          app.ID,
			OrganizationID: app.OrganizationID,
			SeenAt:         seedTimestamp,
		}
		if err := membership.Validate(); err != nil {
			return fmt.Errorf("storetest: invalid seed app_organization %q: %w", app.ID, err)
		}
		if _, err := db.GlobalDB().NewInsert().Model(membership).Exec(ctx); err != nil {
			return fmt.Errorf("storetest: insert seed app_organization %q: %w", app.ID, err)
		}
	}

	agents := []*store.AgentConfig{&seed.VoiceAgent, &seed.TextAgent}
	for _, agent := range agents {
		if err := agent.Validate(); err != nil {
			return fmt.Errorf("storetest: invalid seed agent config %q: %w", agent.ID, err)
		}
		if _, err := db.GlobalDB().NewInsert().Model(agent).Exec(ctx); err != nil {
			return fmt.Errorf("storetest: insert seed agent config %q: %w", agent.ID, err)
		}
	}

	users := []*store.User{&seed.User, &seed.OtherUser}
	for _, user := range users {
		if _, err := db.GlobalDB().NewInsert().Model(user).Exec(ctx); err != nil {
			return fmt.Errorf("storetest: insert seed user %q: %w", user.ID, err)
		}
	}

	// Clear change-feed rows written by the seed triggers so data_changes starts empty.
	if _, err := db.GlobalDB().ExecContext(ctx, "DELETE FROM public.data_changes"); err != nil {
		return fmt.Errorf("storetest: clear seed data_changes: %w", err)
	}
	return nil
}

func seededTemplate(ctx context.Context, baseDSN string) (string, error) {
	suffix := "tpl_sd_" + store.MigrationHash() + "_" + seedHash()
	return testenv.EnsureTemplate(ctx, baseDSN, suffix, func(tplDSN string) error {
		db, err := store.OpenShards(store.Options{DSN: tplDSN, MaxOpenConns: 2, MaxLockConns: 1})
		if err != nil {
			return err
		}
		defer db.Close()
		if err := db.Migrate(ctx); err != nil {
			return err
		}
		if err := insertSeedData(ctx, db, DefaultSeed()); err != nil {
			return err
		}
		if err := testenv.FreezeSeedRows(ctx, db.GlobalDB().DB); err != nil {
			return err
		}
		return testenv.EnableDirtyTracking(ctx, db.GlobalDB().DB)
	})
}

// SeededDatabase returns a freshly cloned, pre-migrated database pre-loaded with DefaultSeed()
// rows frozen by immutability triggers and dirty-table tracking enabled. Clean removes only
// test-created rows while preserving the frozen seed rows across tests.
func SeededDatabase(ctx context.Context, baseDSN, name string) (string, error) {
	tpl, err := seededTemplate(ctx, baseDSN)
	if err != nil {
		return "", err
	}
	return testenv.CloneDatabase(ctx, baseDSN, name, tpl, true)
}
