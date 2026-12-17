-- +goose NO TRANSACTION
-- +goose Up

-- An external thread links to one open thread channel at a time: a thread channel Chat froze or
-- deleted (closed_at set) lets go of it, so the person's next message opens a new channel. The
-- closed rows stay, keyed as before, for erasure and notices that look a thread up by its key.
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS channel_threads_open_thread
    ON channel_threads (customer_id, connector_id, provider_unit_id, thread_key) WHERE closed_at IS NULL;
DROP INDEX CONCURRENTLY IF EXISTS channel_threads_thread;

-- +goose Down
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS channel_threads_thread
    ON channel_threads (customer_id, connector_id, provider_unit_id, thread_key);
DROP INDEX CONCURRENTLY IF EXISTS channel_threads_open_thread;
