-- The embedding cache lookup filters on (model, input_hash) and orders by
-- entry_id; only the (entry_id, model) primary key and the HNSW index existed,
-- so every lookup scanned the whole embeddings table (1.3 s at 100k rows).
CREATE INDEX IF NOT EXISTS embeddings_model_input ON embeddings (model, input_hash, entry_id);
