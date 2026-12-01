package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/uptrace/bun"

	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// AppOrganization records which organization an app was last seen under.
type AppOrganization struct {
	bun.BaseModel `bun:"table:app_organizations,alias:ao"`

	AppID          string    `bun:"app_id,pk"`
	OrganizationID string    `bun:"organization_id,notnull"`
	SeenAt         time.Time `bun:"seen_at,notnull"`
}

// Validate refuses a membership without an app or an organization.
func (m *AppOrganization) Validate() error {
	return validate("app organization").
		required("app_id", m.AppID).
		required("organization_id", m.OrganizationID).
		done()
}

// AppOrganizations are which organization each app belongs to, in the shared database: its
// apps row, whose organization a request naming another moves (auth-refactor T1; until then it
// was app_organizations, a request's word, beside apps, the registration). Every request that
// resolves a policy reads its app's, so they are cached by app.
type AppOrganizations struct {
	store *Store
}

// Upsert records that an app was seen under an organization now: its apps row (and the
// organization's, each made with an empty name when only a request ever named it) takes that
// organization, in a write that outlives ctx within the store's write timeout, and drops what
// every replica had cached of the app's (detachedWrite).
//
// app_organizations is written too, while routers of the release before still read it
// (migration 20270301009900); the later migration that drops the table drops that write.
func (r *AppOrganizations) Upsert(ctx context.Context, membership *AppOrganization) error {
	if err := membership.Validate(); err != nil {
		return stack.Wrap(err)
	}
	membership.SeenAt = time.Now().UTC()
	err := r.store.detachedWrite(ctx, func(ctx context.Context, tx bun.Tx) error {
		// One statement, so the app, its organization and the legacy row move together. The
		// organization a sibling of the statement inserts satisfies apps' foreign key, which is
		// checked as the statement ends.
		_, err := tx.NewRaw(`WITH organization AS (
  INSERT INTO organizations (id, name) VALUES (?1, '') ON CONFLICT (id) DO NOTHING
), legacy AS (
  INSERT INTO app_organizations (app_id, organization_id, seen_at) VALUES (?0, ?1, ?2)
  ON CONFLICT (app_id) DO UPDATE SET organization_id = EXCLUDED.organization_id, seen_at = EXCLUDED.seen_at
)
INSERT INTO apps AS ap (id, organization_id, name) VALUES (?0, ?1, '')
ON CONFLICT (id) DO UPDATE SET organization_id = EXCLUDED.organization_id
WHERE ap.organization_id <> EXCLUDED.organization_id`, membership.AppID, membership.OrganizationID, membership.SeenAt).Exec(ctx)
		return err
	}, func() []string {
		return []string{appOrganizationKey(membership.AppID), appPoliciesKey(membership.AppID)}
	})
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: join organization: %w", err))
	}
	return nil
}

// Get returns the organization an app belongs to, through the cache, or the zero membership for
// an app with no row. SeenAt is not kept on apps and is always zero.
func (r *AppOrganizations) Get(ctx context.Context, appID string) (AppOrganization, error) {
	return cached(ctx, r.store, appOrganizationKey(appID), func(ctx context.Context) (AppOrganization, error) {
		var app App
		err := r.store.global.NewSelect().Model(&app).Column("id", "organization_id").Where("id = ?", appID).Scan(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return AppOrganization{}, nil
		}
		if err != nil {
			return AppOrganization{}, stack.Wrap(fmt.Errorf("store: organization of: %w", err))
		}
		return AppOrganization{AppID: app.ID, OrganizationID: app.OrganizationID}, nil
	})
}

// Holds reports whether an app is the organization's.
func (r *AppOrganizations) Holds(ctx context.Context, organizationID, appID string) (bool, error) {
	if appID == "" || organizationID == "" {
		return false, nil
	}
	owner, err := r.OrganizationOf(ctx, appID)
	if err != nil {
		return false, err
	}
	return owner == organizationID, nil
}

// OrganizationOf is the organization an app belongs to, through the cache. It is empty for an
// app with no row.
func (r *AppOrganizations) OrganizationOf(ctx context.Context, appID string) (string, error) {
	membership, err := r.Get(ctx, appID)
	if err != nil {
		return "", err
	}
	return membership.OrganizationID, nil
}

// OrganizationsOf is OrganizationOf of every app, read from Postgres rather than the cache, in
// one statement however many there are. An app with no row is left out.
func (r *AppOrganizations) OrganizationsOf(ctx context.Context, appIDs []string) (map[string]string, error) {
	var apps []App
	err := r.store.global.NewSelect().Model(&apps).Column("id", "organization_id").Where("id IN (?)", bun.In(appIDs)).Scan(ctx)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("store: organizations of apps: %w", err))
	}
	owners := make(map[string]string, len(apps))
	for _, app := range apps {
		if app.OrganizationID != "" {
			owners[app.ID] = app.OrganizationID
		}
	}
	return owners, nil
}

// Apps is every app of an organization: its Members, and the app whose id is the
// organization's, for an app that is its own.
func (r *AppOrganizations) Apps(ctx context.Context, organizationID string) ([]string, error) {
	members, err := r.Members(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	apps := []string{organizationID}
	for _, app := range members {
		if app != organizationID {
			apps = append(apps, app)
		}
	}
	return apps, nil
}

// Members is every app of an organization, in order.
func (r *AppOrganizations) Members(ctx context.Context, organizationID string) ([]string, error) {
	var members []string
	err := r.store.global.NewSelect().Model((*App)(nil)).Column("id").
		Where("organization_id = ?", organizationID).OrderExpr("1").Scan(ctx, &members)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("store: organization apps: %w", err))
	}
	return members, nil
}

// ActivityApps is Apps for a read of what an organization did: the app whose id is the
// organization's counts unless it belongs to another organization, so an app of another
// organization with that id is not told as this one's.
func (r *AppOrganizations) ActivityApps(ctx context.Context, organizationID string) ([]string, error) {
	apps, err := r.Apps(ctx, organizationID)
	if err != nil {
		return nil, err
	}
	var own bool
	err = r.store.global.NewRaw(`SELECT NOT EXISTS (SELECT 1 FROM apps WHERE id = ?0 AND organization_id <> ?0)`,
		organizationID).Scan(ctx, &own)
	if err != nil {
		return nil, stack.Wrap(fmt.Errorf("store: organization activity apps: %w", err))
	}
	if !own {
		// Apps puts the organization's own id first.
		return apps[1:], nil
	}
	return apps, nil
}

func appOrganizationKey(appID string) string { return cacheKey("app-organization", appID) }
