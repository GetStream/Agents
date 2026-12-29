-- +goose NO TRANSACTION
-- +goose Up

-- Unowned playground sessions swept after 24 hours if their caller exited without DeleteSession.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_agent_sessions_unowned_playground
    ON agent_sessions (COALESCE(last_response_at, closed_at, created_at), id)
    WHERE user_id = '' AND custom->>'origin' = 'playground';

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS idx_agent_sessions_unowned_playground;
