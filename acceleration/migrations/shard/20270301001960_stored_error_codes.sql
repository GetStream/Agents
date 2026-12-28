-- +goose Up
SET LOCAL lock_timeout = '5s';

-- error_code contains the code of the error in the error column. A program can use it to select
-- an action. The value is a code from internal/errcode, the same code as the HTTP answer to the
-- same failure. NULL means that the row has no error, or that the router wrote the row before it
-- stored the code.
ALTER TABLE agent_responses ADD COLUMN IF NOT EXISTS error_code text;
ALTER TABLE recordings ADD COLUMN IF NOT EXISTS error_code text;

-- +goose Down
ALTER TABLE recordings DROP COLUMN IF EXISTS error_code;
ALTER TABLE agent_responses DROP COLUMN IF EXISTS error_code;
