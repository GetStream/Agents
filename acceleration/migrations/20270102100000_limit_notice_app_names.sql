-- +goose Up

-- The app's display name, from X-Stream-App-Name on the request that hit the limit, kept so a
-- notice posted by a later sweep still names the app.
ALTER TABLE limit_notices
    ADD COLUMN app_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE limit_notices
    DROP COLUMN app_name;
