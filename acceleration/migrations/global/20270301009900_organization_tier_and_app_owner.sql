-- auth-refactor T1 (expand): an organization's tier and KYC status live on organizations,
-- and the organization an app belongs to on apps, so organization_tiers and
-- app_organizations can go. They are not dropped here: routers of the release before read and
-- write them until every router runs this one, and they are still written beside the new
-- columns, so rolling back loses nothing. A later migration copies what those routers wrote
-- meanwhile and drops both.
--
-- The organization an app belongs to keeps today's rule: the one a request last named for it
-- wins over the one it was registered under, so a seen app's row takes the seen organization.
-- An app or organization only a request ever named gets a row with an empty name, which is
-- what a request's organization and app have always had (no name travels with them).

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE organizations ADD COLUMN IF NOT EXISTS tier text NOT NULL DEFAULT '';
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS tier_seen_at timestamp with time zone;
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS kyc_verified boolean;

INSERT INTO organizations (id, name)
SELECT organization_id, '' FROM organization_tiers
UNION
SELECT organization_id, '' FROM app_organizations
ON CONFLICT (id) DO NOTHING;

UPDATE organizations AS o
SET tier = t.tier, tier_seen_at = t.seen_at
FROM organization_tiers AS t
WHERE t.organization_id = o.id
  AND (o.tier_seen_at IS NULL OR o.tier_seen_at < t.seen_at);

INSERT INTO apps (id, organization_id, name)
SELECT app_id, organization_id, '' FROM app_organizations
ON CONFLICT (id) DO UPDATE SET organization_id = EXCLUDED.organization_id;

-- +goose Down
SET LOCAL lock_timeout = '5s';
-- Rows the Up added to organizations and apps stay: they are what organization_tiers and
-- app_organizations, both still written, say anyway.
ALTER TABLE organizations DROP COLUMN IF EXISTS kyc_verified;
ALTER TABLE organizations DROP COLUMN IF EXISTS tier_seen_at;
ALTER TABLE organizations DROP COLUMN IF EXISTS tier;
