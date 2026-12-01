//go:build integration

package store

import (
	"time"
)

// The migration that moves an organization's tier onto organizations and an app's organization
// onto apps (20270301009900) keeps the rule the routers read by before it: the organization a
// request last named for an app wins over the one it was registered under, an app or
// organization only a request named gets a row, and the tier is the latest one seen.
func (s *StoreSuite) TestTheOwnerMigrationKeepsWhatTheRoutersReadBefore() {
	opened, err := Open(s.emptyDatabase("owner_migration"))
	s.Require().NoError(err)
	defer opened.Close()
	s.upTo(opened, globalSet, 20270301009900-1)

	seenAt := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	for _, statement := range []string{
		`INSERT INTO organizations (id, name) VALUES ('org-a', 'A'), ('org-b', 'B')`,
		// Registered only, registered and seen under another, and an app named like its organization.
		`INSERT INTO apps (id, organization_id, name) VALUES ('app-registered', 'org-a', 'registered'),
			('app-moved', 'org-a', 'moved'), ('org-b', 'org-b', 'own')`,
		// Seen only, under an organization nobody registered, and the moved app's new owner.
		`INSERT INTO app_organizations (app_id, organization_id, seen_at) VALUES
			('app-seen', 'org-seen', now()), ('app-moved', 'org-b', now())`,
		`INSERT INTO organization_tiers (organization_id, tier, seen_at) VALUES
			('org-a', 'pro', '2026-11-30 12:00:00+00'), ('org-tier-only', 'free', '2026-11-30 12:00:00+00')`,
	} {
		_, err := opened.global.ExecContext(s.ctx, statement)
		s.Require().NoError(err, statement)
	}

	s.upTo(opened, globalSet, 20270301009900)

	owners, err := opened.AppOrganizations.OrganizationsOf(s.ctx, []string{"app-registered", "app-moved", "app-seen", "org-b", "app-never"})
	s.Require().NoError(err)
	s.Equal(map[string]string{
		"app-registered": "org-a",
		"app-moved":      "org-b",
		"app-seen":       "org-seen",
		"org-b":          "org-b",
	}, owners, "seen wins over registered; registered stands; seen-only gets a row; an app neither names has none")

	members, err := opened.AppOrganizations.Members(s.ctx, "org-a")
	s.Require().NoError(err)
	s.Equal([]string{"app-registered"}, members, "an app seen under another organization left this one")

	own, err := opened.AppOrganizations.ActivityApps(s.ctx, "org-b")
	s.Require().NoError(err)
	s.Equal([]string{"org-b", "app-moved"}, own, "an app named like its organization is still its own")

	for organization, want := range map[string]string{"org-a": "pro", "org-tier-only": "free", "org-b": ""} {
		tier, err := opened.OrganizationTiers.Get(s.ctx, organization)
		s.Require().NoError(err)
		s.Equal(want, tier.Tier, organization)
		if want != "" {
			s.True(seenAt.Equal(tier.SeenAt), organization)
		}
	}

	var name string
	s.Require().NoError(opened.global.QueryRowContext(s.ctx, `SELECT name FROM organizations WHERE id = 'org-a'`).Scan(&name))
	s.Equal("A", name, "a registered organization keeps its name")
}
