-- +goose Up
SET LOCAL lock_timeout = '5s';

-- user_id is the end user a simulation's conversations are held for, which its tool calls
-- carry. Empty holds them for nobody.
ALTER TABLE simulations ADD COLUMN IF NOT EXISTS user_id text DEFAULT '' NOT NULL;

-- +goose Down
ALTER TABLE simulations DROP COLUMN IF EXISTS user_id;
