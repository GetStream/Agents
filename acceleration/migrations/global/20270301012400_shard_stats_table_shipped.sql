-- +goose Up
SET LOCAL lock_timeout = '5s';

-- Per-table progress for Store.ShipStats so one slow or failing rollup table cannot stall the
-- other tables behind it. shard_stats_shipped remains the shard-wide floor across all tables.
CREATE TABLE IF NOT EXISTS shard_stats_table_shipped (
    shard TEXT NOT NULL,
    table_name TEXT NOT NULL,
    shipped_through TIMESTAMPTZ NOT NULL,
    shipped_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (shard, table_name)
);

-- +goose Down
SET LOCAL lock_timeout = '5s';
DROP TABLE IF EXISTS shard_stats_table_shipped;
