-- +goose Up
SET LOCAL lock_timeout = '5s';

-- A conversation reopened on another router keeps the override it opened with.
-- NULL keeps the router default, including for rows saved before this column.
ALTER TABLE agent_sessions ADD COLUMN IF NOT EXISTS max_tool_rounds integer;

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN IF EXISTS max_tool_rounds;
