-- +goose Up
ALTER TABLE session_index ADD COLUMN IF NOT EXISTS ephemeral BOOLEAN NOT NULL DEFAULT FALSE;

-- +goose Down
ALTER TABLE session_index DROP COLUMN IF EXISTS ephemeral;
