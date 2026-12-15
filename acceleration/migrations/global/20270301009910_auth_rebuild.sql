-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Organizations carry their own billing tier directly. Keep organization_tiers and
-- app_organizations intact during rollout so the previous release can still read/write them;
-- drop both in a follow-up migration once no running build references them. Old builds write
-- them until then: 20270301009960 can copy those writes again, and the follow-up migration
-- runs that copy before it drops the tables.
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS tier text NOT NULL DEFAULT '';

-- Backfill organizations from organization_tiers (both existing and proxy-only orgs).
INSERT INTO organizations (id, name, tier)
SELECT ot.organization_id, ot.organization_id, ot.tier
FROM organization_tiers ot
ON CONFLICT (id) DO UPDATE
SET tier = EXCLUDED.tier
WHERE organizations.tier = '';

-- Ensure every organization referenced by app_organizations exists before upserting apps.
INSERT INTO organizations (id, name)
SELECT DISTINCT ao.organization_id, ao.organization_id
FROM app_organizations ao
ON CONFLICT (id) DO NOTHING;

-- Backfill apps and their latest organization membership from app_organizations.
INSERT INTO apps (id, organization_id, name)
SELECT ao.app_id, ao.organization_id, ao.app_id
FROM app_organizations ao
ON CONFLICT (id) DO UPDATE
SET organization_id = EXCLUDED.organization_id;

-- Allow management API organization and app upserts to record audit entries.
ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_resource_type_check;
ALTER TABLE audit_log
    ADD CONSTRAINT audit_log_resource_type_check CHECK ((resource_type = ANY (ARRAY[
        'agent_config'::text, 'skill'::text, 'knowledge'::text, 'knowledge_url'::text,
        'router_config'::text, 'plugin'::text, 'policy'::text, 'price_list'::text,
        'end_user'::text, 'limit'::text, 'provider_key'::text, 'organization'::text, 'app'::text
    ]))) NOT VALID;

-- +goose Down
SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT IF EXISTS audit_log_resource_type_check;
ALTER TABLE audit_log
    ADD CONSTRAINT audit_log_resource_type_check CHECK ((resource_type = ANY (ARRAY[
        'agent_config'::text, 'skill'::text, 'knowledge'::text, 'knowledge_url'::text,
        'router_config'::text, 'plugin'::text, 'policy'::text, 'price_list'::text,
        'end_user'::text, 'limit'::text, 'provider_key'::text
    ]))) NOT VALID;

ALTER TABLE organizations DROP COLUMN IF EXISTS tier;
