-- EmbedCached reuses an identical bounded input by looking vectors up on
-- (model, input_hash) once per pending entry on every backfill pass. The
-- primary key covers (entry_id, model) only, so without this index each
-- lookup scans the whole embeddings table, which grows to one row per entry.
CREATE INDEX IF NOT EXISTS embeddings_model_input_hash ON embeddings (model, input_hash);
