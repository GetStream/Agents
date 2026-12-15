-- +goose Up
SET LOCAL lock_timeout = '5s';

-- error_code contains the code of the error in the error column. A program can use it to select
-- an action. The value is a code from internal/errcode, the same code as the HTTP answer to the
-- same failure. NULL means that the row has no error, or that the router wrote the row before it
-- stored the code.
ALTER TABLE knowledge_documents ADD COLUMN IF NOT EXISTS error_code text;
ALTER TABLE knowledge_urls ADD COLUMN IF NOT EXISTS error_code text;
ALTER TABLE simulation_cases ADD COLUMN IF NOT EXISTS error_code text;
ALTER TABLE simulation_runs ADD COLUMN IF NOT EXISTS error_code text;
ALTER TABLE voice_bindings ADD COLUMN IF NOT EXISTS error_code text;

-- +goose Down
ALTER TABLE voice_bindings DROP COLUMN IF EXISTS error_code;
ALTER TABLE simulation_runs DROP COLUMN IF EXISTS error_code;
ALTER TABLE simulation_cases DROP COLUMN IF EXISTS error_code;
ALTER TABLE knowledge_urls DROP COLUMN IF EXISTS error_code;
ALTER TABLE knowledge_documents DROP COLUMN IF EXISTS error_code;
