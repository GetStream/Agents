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

// OrganizationTier is the tier Stream last sent for an organization, an opaque string, kept for
// work no request carried.
type OrganizationTier struct {
	bun.BaseModel `bun:"table:organization_tiers,alias:ot"`

	OrganizationID string    `bun:"organization_id,pk"`
	Tier           string    `bun:"tier,notnull"`
	SeenAt         time.Time `bun:"seen_at,notnull"`
}

// Validate refuses a tier without an organization, a tier or when it was seen.
func (t *OrganizationTier) Validate() error {
	return validate("organization tier").
		required("organization_id", t.OrganizationID).
		required("tier", t.Tier).
		check(!t.SeenAt.IsZero(), "seen_at", "is required").
		done()
}

// OrganizationTiers are the tiers organizations were last seen with, in the shared database.
type OrganizationTiers struct {
	store *Store
}

// Upsert records the tier an organization was seen with at its SeenAt, on its organizations row
// (made with an empty name for an organization only a request ever named). A tier seen earlier
// than the one recorded changes nothing: routers write what they saw in the background, and
// two writes may land in either order. Earlier is by each writing router's clock, so routers
// whose clocks disagree by more than the gap between two tiers may keep the older.
//
// It is written to organization_tiers too, the same way, while routers of the release before
// still read it (auth-refactor T1, migration 20270301009900); the later migration that drops
// the table drops that write.
func (r *OrganizationTiers) Upsert(ctx context.Context, seen *OrganizationTier) error {
	if err := seen.Validate(); err != nil {
		return stack.Wrap(err)
	}
	seen.SeenAt = seen.SeenAt.UTC()
	// One statement, so both rows move together.
	_, err := r.store.global.NewRaw(`WITH legacy AS (
  INSERT INTO organization_tiers AS ot (organization_id, tier, seen_at) VALUES (?0, ?1, ?2)
  ON CONFLICT (organization_id) DO UPDATE SET tier = EXCLUDED.tier, seen_at = EXCLUDED.seen_at
  WHERE ot.seen_at < EXCLUDED.seen_at
)
INSERT INTO organizations AS o (id, name, tier, tier_seen_at) VALUES (?0, '', ?1, ?2)
ON CONFLICT (id) DO UPDATE SET tier = EXCLUDED.tier, tier_seen_at = EXCLUDED.tier_seen_at
WHERE o.tier_seen_at IS NULL OR o.tier_seen_at < EXCLUDED.tier_seen_at`,
		seen.OrganizationID, seen.Tier, seen.SeenAt).Exec(ctx)
	if err != nil {
		return stack.Wrap(fmt.Errorf("store: set organization tier: %w", err))
	}
	return nil
}

// Get returns the tier an organization was last seen with, from its organizations row, or the
// zero row for one never seen with any.
func (r *OrganizationTiers) Get(ctx context.Context, organizationID string) (OrganizationTier, error) {
	var row struct {
		Tier       string     `bun:"tier"`
		TierSeenAt *time.Time `bun:"tier_seen_at"`
	}
	err := r.store.global.NewSelect().Table("organizations").Column("tier", "tier_seen_at").
		Where("id = ?", organizationID).Scan(ctx, &row)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (row.Tier == "" || row.TierSeenAt == nil)) {
		return OrganizationTier{}, nil
	}
	if err != nil {
		return OrganizationTier{}, stack.Wrap(fmt.Errorf("store: tier of: %w", err))
	}
	return OrganizationTier{OrganizationID: organizationID, Tier: row.Tier, SeenAt: row.TierSeenAt.UTC()}, nil
}
