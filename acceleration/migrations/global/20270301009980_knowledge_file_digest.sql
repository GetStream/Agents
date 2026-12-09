-- +goose Up
SET LOCAL lock_timeout = '5s';

-- sha256 is the hex SHA-256 of the file a document was uploaded as. A sync that declares its
-- folder's files by digest is told which ones the knowledge base does not hold yet, so a file
-- that did not change is not uploaded and read again. NULL for posted text, and for a file
-- uploaded before the digest was kept.
ALTER TABLE knowledge_documents ADD COLUMN IF NOT EXISTS sha256 text;

-- +goose Down
ALTER TABLE knowledge_documents DROP COLUMN IF EXISTS sha256;
