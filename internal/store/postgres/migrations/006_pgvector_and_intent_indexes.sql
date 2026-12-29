-- contextdb:no-tx
-- Add native pgvector column for SQL cosine similarity search and indexes for
-- recovery event lookups and vector deletion by node_id.
CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;
ALTER TABLE vector_entries ADD COLUMN IF NOT EXISTS embedding vector;
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_events_ns_type_op
    ON events (namespace, type, (payload->>'operation_id'), tx_time);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_events_ns_type_id
    ON events (namespace, type, (payload->>'id'), tx_time);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_vector_entries_ns_node
    ON vector_entries (namespace, node_id);
