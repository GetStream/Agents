-- +goose Up
SET LOCAL lock_timeout = '5s';

-- channel_id is the thread channel a staff message was sent in. A thread's key holds a row for
-- each channel it had once channel_threads_thread is gone, so a status of the message finds its
-- channel by this, not by the key, which names the channel open now. A row sent before this
-- release has none and is found by the key.
ALTER TABLE bridge_messages ADD COLUMN IF NOT EXISTS channel_id text;

-- +goose Down
SET LOCAL lock_timeout = '5s';
ALTER TABLE bridge_messages DROP COLUMN IF EXISTS channel_id;
