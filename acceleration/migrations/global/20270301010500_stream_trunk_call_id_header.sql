-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The SIP header a shared line's rules read the call id from. Empty is the header every
-- sender knows, which a line whose password only vendors and the router hold may use.
ALTER TABLE stream_trunks ADD COLUMN IF NOT EXISTS call_id_header text NOT NULL DEFAULT '';

-- +goose Down
SET LOCAL lock_timeout = '5s';

ALTER TABLE stream_trunks DROP COLUMN IF EXISTS call_id_header;
