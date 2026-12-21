-- +goose Up
SET LOCAL lock_timeout = '5s';

-- The routing rule of a number on the customer's own trunk that reads its trunk's call id
-- header. A rule with another id, such as one an older router made, still reads
-- X-Stream-Call-Id and is put again.
ALTER TABLE phone_numbers ADD COLUMN IF NOT EXISTS hidden_route_id text;

-- +goose Down
SET LOCAL lock_timeout = '5s';

ALTER TABLE phone_numbers DROP COLUMN IF EXISTS hidden_route_id;
