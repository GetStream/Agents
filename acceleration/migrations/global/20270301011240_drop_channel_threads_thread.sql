-- +goose NO TRANSACTION
-- +goose Up

-- Routers of this release link a thread with ON CONFLICT ... WHERE closed_at IS NULL, which
-- channel_threads_open_thread answers, so the full index can go. After that, a thread whose
-- channel closed gets a new open row and channel, and the closed row stays for erasure and
-- notices. A router from before the open-thread index cannot link once this runs, so deploy it
-- only after every shard runs the release that added that index.
-- A thread's rows, closed ones included, are still looked up by its key (GetByKey, ByThreadKey,
-- erasure), so a plain index on the same columns takes the full one's place before it goes.
CREATE INDEX CONCURRENTLY IF NOT EXISTS channel_threads_key
    ON channel_threads (customer_id, connector_id, provider_unit_id, thread_key);
DROP INDEX CONCURRENTLY IF EXISTS channel_threads_thread;

-- +goose Down
-- A closed thread and the open one after it share a key, which the full index refuses, and a
-- failed concurrent build would leave an invalid index that IF NOT EXISTS then skips. So this
-- refuses while such keys exist: rolling back below this migration needs them deduplicated first,
-- such as by deleting each closed row that has a later row of the same key, after erasing its
-- channel. The release that added the open-thread index runs without the full one, so rolling
-- back to it needs no Down at all.
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM channel_threads
               GROUP BY customer_id, connector_id, provider_unit_id, thread_key HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'channel_threads holds several rows of one thread: deduplicate them before recreating channel_threads_thread';
    END IF;
END $$;
-- +goose StatementEnd
-- An invalid index left by an earlier try, such as one a concurrent insert of a second row of a
-- thread failed, would be skipped by IF NOT EXISTS, so it goes first and is built anew.
DROP INDEX CONCURRENTLY IF EXISTS channel_threads_thread;
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS channel_threads_thread
    ON channel_threads (customer_id, connector_id, provider_unit_id, thread_key);
DROP INDEX CONCURRENTLY IF EXISTS channel_threads_key;
