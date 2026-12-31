-- semantic_queries cached every distinct watch description and search query
-- forever. Recency comes from created_at so the service can evict the least
-- recently used rows per user and model; existing rows share the migration
-- time, which only ranks them as equally old.
ALTER TABLE semantic_queries ADD COLUMN IF NOT EXISTS created_at timestamptz NOT NULL DEFAULT now();
