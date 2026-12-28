-- +goose Up
SET LOCAL lock_timeout = '5s';

-- state_changed_at is when, in Chat, the freeze, unfreeze or delete last recorded on the thread
-- channel happened, so a retry of an older one that arrives later changes nothing; deleted says
-- Chat deleted the channel, which no unfreeze reopens.
ALTER TABLE channel_threads ADD COLUMN IF NOT EXISTS state_changed_at timestamptz;
ALTER TABLE channel_threads ADD COLUMN IF NOT EXISTS deleted boolean NOT NULL DEFAULT false;
-- frozen_at and unfrozen_at are the latest freeze of the channel and the unfreeze after it, kept
-- once it is open again, so an event Chat wrote while it was frozen is ignored however late it
-- arrives.
ALTER TABLE channel_threads ADD COLUMN IF NOT EXISTS frozen_at timestamptz;
ALTER TABLE channel_threads ADD COLUMN IF NOT EXISTS unfrozen_at timestamptz;
-- prior_unfrozen_at is the unfreeze before unfrozen_at when unfrozen_at's freeze has not arrived:
-- that freeze came after it, so a late freeze at or before it starts no window.
ALTER TABLE channel_threads ADD COLUMN IF NOT EXISTS prior_unfrozen_at timestamptz;

-- +goose Down
ALTER TABLE channel_threads DROP COLUMN IF EXISTS prior_unfrozen_at;
ALTER TABLE channel_threads DROP COLUMN IF EXISTS unfrozen_at;
ALTER TABLE channel_threads DROP COLUMN IF EXISTS frozen_at;
ALTER TABLE channel_threads DROP COLUMN IF EXISTS deleted;
ALTER TABLE channel_threads DROP COLUMN IF EXISTS state_changed_at;
