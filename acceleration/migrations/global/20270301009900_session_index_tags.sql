-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The shared copy of agent_sessions.tags (shard migration 20270301001950), since the session
-- lists read every column of a session from the copy (Store.ShipIndex).
ALTER TABLE session_index ADD COLUMN IF NOT EXISTS tags jsonb;

-- +goose Down
ALTER TABLE session_index DROP COLUMN IF EXISTS tags;
