-- contextdb:no-tx
-- Index all node versions without locking writes during live upgrades.
-- A historical query can match text that was later revised, so candidate
-- selection must not be limited to current versions.
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_nodes_lexical_trgm
    ON nodes USING gin ((lower(CASE
        WHEN jsonb_typeof(properties->'text') = 'string' THEN properties->>'text'
        WHEN jsonb_typeof(properties->'content') = 'string' THEN properties->>'content'
        ELSE '' END)) public.gin_trgm_ops);
