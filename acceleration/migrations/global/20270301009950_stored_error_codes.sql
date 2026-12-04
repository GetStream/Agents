-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The code of the error next to it, for a program to branch on: a code of internal/errcode, the
-- one the HTTP answer to the same failure has. NULL is a row with no error, or one written
-- before the code was kept.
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
