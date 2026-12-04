-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The code of the error next to it, for a program to branch on: a code of internal/errcode, the
-- one the HTTP answer to the same failure has. NULL is a row with no error, or one written
-- before the code was kept.
ALTER TABLE agent_responses ADD COLUMN IF NOT EXISTS error_code text;
ALTER TABLE recordings ADD COLUMN IF NOT EXISTS error_code text;

-- +goose Down
ALTER TABLE recordings DROP COLUMN IF EXISTS error_code;
ALTER TABLE agent_responses DROP COLUMN IF EXISTS error_code;
