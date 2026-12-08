-- +goose Up

-- The display name Stream last sent for each organization in X-Stream-Organization-Name, kept
-- for operator Slack notifications (first-refusal limit notices and hourly cost anomaly notices).
CREATE TABLE organization_names (
    organization_id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL
);

ALTER TABLE limit_notices
    ADD COLUMN organization_name TEXT NOT NULL DEFAULT '';

ALTER TABLE cost_anomaly_notices
    ADD COLUMN organization_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE cost_anomaly_notices
    DROP COLUMN organization_name;

ALTER TABLE limit_notices
    DROP COLUMN organization_name;

DROP TABLE organization_names;
