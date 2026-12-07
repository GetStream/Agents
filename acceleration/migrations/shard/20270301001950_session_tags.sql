-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The cost labels the session's caller opened it with, over its config's, so a session carried on
-- from its row is billed under them again. The project merged in from project_id is not among them:
-- it is project_tag. NULL is none, or a session opened before this was kept, which is carried on with
-- its config's tags alone.
ALTER TABLE agent_sessions ADD COLUMN IF NOT EXISTS tags jsonb;

-- +goose Down
ALTER TABLE agent_sessions DROP COLUMN IF EXISTS tags;
