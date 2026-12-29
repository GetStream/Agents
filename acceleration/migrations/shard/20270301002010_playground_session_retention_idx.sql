-- +goose NO TRANSACTION
-- +goose Up

-- Unowned ephemeral (playground/CLI test) sessions swept after 24 hours if their caller exited
-- without DeleteSession.
ALTER TABLE agent_sessions ADD COLUMN IF NOT EXISTS ephemeral BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_agent_sessions_unowned_playground
    ON agent_sessions (COALESCE(last_response_at, closed_at, created_at), id)
    WHERE user_id = '' AND ephemeral;

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_agent_sessions_unowned_playground;
ALTER TABLE agent_sessions DROP COLUMN IF EXISTS ephemeral;
