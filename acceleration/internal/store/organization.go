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

// Organization owns apps. It exists so a bill and a rate limit have something to name that
// outlives any one app.
type Organization struct {
	bun.BaseModel `bun:"table:organizations,alias:o"`

	ID        string    `bun:"id,pk"`
	Name      string    `bun:"name,notnull"`
	CreatedAt time.Time `bun:"created_at,notnull"`
}

// Validate refuses an organization with no name.
func (o *Organization) Validate() error {
	return validate("organization").required("name", o.Name).done()
}

// Organizations are the organizations apps belong to, in the shared database.
type Organizations struct {
	store *Store
}

// Insert stores a new organization and fills in its id and timestamp.
func (r *Organizations) Insert(ctx context.Context, org *Organization) error {
	if err := org.Validate(); err != nil {
		return stack.Wrap(err)
	}

	org.ID = newID()
	org.CreatedAt = time.Now().UTC()

	if _, err := r.store.global.NewInsert().Model(org).Exec(ctx); err != nil {
		return stack.Wrap(fmt.Errorf("store: create organization: %w", err))
	}
	return nil
}

// OrganizationState is what the router keeps of an organization for its work: its tier and
// whether it passed KYC, as Stream last sent them.
type OrganizationState struct {
	ID   string
	Name string
	// Tier is empty when none was ever sent, and TierSeenAt then nil.
	Tier       string
	TierSeenAt *time.Time
	// KYCVerified is nil when Stream never said.
	KYCVerified *bool
}

// Sync records what Stream says of an organization at seenAt, creating its row (with an empty
// name) when nothing named it before. An empty tier leaves the tier as it is, and so does a tier
// seen earlier than the one recorded, as for a tier a request carried (OrganizationTiers.Upsert);
// a nil kycVerified leaves KYC as it is. The tier is written to organization_tiers too, in the
// same statement, while routers of the release before still read it (migration 20270301009900).
func (r *Organizations) Sync(ctx context.Context, organizationID, tier string, kycVerified *bool, seenAt time.Time) error {
	if organizationID == "" {
		return stack.Wrap(fmt.Errorf("store: sync organization: organization_id is required"))
	}
	seenAt = seenAt.UTC()
	var tierSeenAt *time.Time
	if tier != "" {
		tierSeenAt = &seenAt
	}
	_, err := r.store.global.NewRaw(`WITH legacy AS (
  INSERT INTO organization_tiers AS ot (organization_id, tier, seen_at)
  SELECT ?0, ?1, ?2 WHERE ?1 <> ''
  ON CONFLICT (organization_id) DO UPDATE SET tier = EXCLUDED.tier, seen_at = EXCLUDED.seen_at
  WHERE ot.seen_at < EXCLUDED.seen_at
)
INSERT INTO organizations AS o (id, name, tier, tier_seen_at, kyc_verified) VALUES (?0, '', ?1, ?3, ?4)
ON CONFLICT (id) DO UPDATE SET
  tier = CASE WHEN EXCLUDED.tier_seen_at IS NOT NULL AND (o.tier_seen_at IS NULL OR o.tier_seen_at < EXCLUDED.tier_seen_at)
    THEN EXCLUDED.tier ELSE o.tier END,
  tier_seen_at = CASE WHEN EXCLUDED.tier_seen_at IS NOT NULL AND (o.tier_seen_at IS NULL OR o.tier_seen_at < EXCLUDED.tier_seen_at)
    THEN EXCLUDED.tier_seen_at ELSE o.tier_seen_at END,
  kyc_verified = COALESCE(EXCLUDED.kyc_verified, o.kyc_verified)`,
		organizationID, tier, seenAt, tierSeenAt, kycVerified).Exec(ctx)
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: sync organization: %w", err))
	}
	return nil
}

// State returns what is kept of an organization, and false for one nothing ever named.
func (r *Organizations) State(ctx context.Context, organizationID string) (OrganizationState, bool, error) {
	var row struct {
		ID          string     `bun:"id"`
		Name        string     `bun:"name"`
		Tier        string     `bun:"tier"`
		TierSeenAt  *time.Time `bun:"tier_seen_at"`
		KYCVerified *bool      `bun:"kyc_verified"`
	}
	err := r.store.global.NewSelect().Table("organizations").
		Column("id", "name", "tier", "tier_seen_at", "kyc_verified").
		Where("id = ?", organizationID).Scan(ctx, &row)
	if errors.Is(err, sql.ErrNoRows) {
		return OrganizationState{}, false, nil
	}
	if err != nil {
		return OrganizationState{}, false, stack.Wrap(fmt.Errorf("store: read organization: %w", err))
	}
	return OrganizationState{ID: row.ID, Name: row.Name, Tier: row.Tier, TierSeenAt: row.TierSeenAt, KYCVerified: row.KYCVerified}, true, nil
}
