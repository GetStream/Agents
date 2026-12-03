-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Organizations carry their own billing tier directly, replacing organization_tiers.
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS tier text NOT NULL DEFAULT '';

UPDATE organizations o
SET tier = ot.tier
FROM organization_tiers ot
WHERE ot.organization_id = o.id AND o.tier = '';

DROP TABLE IF EXISTS organization_tiers;
DROP TABLE IF EXISTS app_organizations;

-- +goose Down
SET LOCAL lock_timeout = '5s';

CREATE TABLE IF NOT EXISTS app_organizations (
    app_id          text        PRIMARY KEY,
    organization_id text        NOT NULL,
    seen_at         timestamptz NOT NULL
);
CREATE INDEX IF NOT EXISTS app_organizations_organization_idx ON app_organizations (organization_id);

CREATE TABLE IF NOT EXISTS organization_tiers (
    organization_id text        PRIMARY KEY,
    tier            text        NOT NULL CHECK (tier <> ''),
    seen_at         timestamptz NOT NULL
);

ALTER TABLE organizations DROP COLUMN IF EXISTS tier;
