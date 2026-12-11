-- +goose NO TRANSACTION
-- +goose Up

-- The records that name a provider app, which an event on its route is verified against. It
-- does not ask that one app holds the id, so the unique index on the same columns can go later.
-- Built without stopping writes; a build that fails is built again in Go (store.usageIndexes).
CREATE INDEX CONCURRENTLY IF NOT EXISTS connector_oauth_clients_provider_app_idx
    ON connector_oauth_clients (connector_id, provider_app_id);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS connector_oauth_clients_provider_app_idx;
