-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Routers of the release before 20270301009910 keep writing organization_tiers and
-- app_organizations until the last of them is gone, and this release never reads those two
-- tables. copy_legacy_organizations() brings what they wrote since the first copy into
-- organizations and apps. Run it once every old router is gone, and again as the first
-- statement of the migration that drops the two tables.
--
-- Until the old tables are dropped they are the truth for what an old router wrote, so this
-- copy overwrites the tier of an organization and the organization of an app with theirs. Do not
-- change a tier or an app's organization through the management API between the deploy and this
-- copy: the copy would undo it.

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION copy_legacy_organizations() RETURNS void
    LANGUAGE sql
    AS $$
    INSERT INTO organizations (id, name, tier)
    SELECT organization_id, organization_id, tier FROM organization_tiers
    ON CONFLICT (id) DO UPDATE SET tier = EXCLUDED.tier;

    INSERT INTO organizations (id, name)
    SELECT DISTINCT organization_id, organization_id FROM app_organizations
    ON CONFLICT (id) DO NOTHING;

    INSERT INTO apps (id, organization_id, name)
    SELECT app_id, organization_id, app_id FROM app_organizations
    ON CONFLICT (id) DO UPDATE SET organization_id = EXCLUDED.organization_id;
$$;
-- +goose StatementEnd

-- +goose Down
SET LOCAL lock_timeout = '5s';

DROP FUNCTION IF EXISTS copy_legacy_organizations();
