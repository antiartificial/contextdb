-- Persist source properties (domain credibility) and event origin metadata.
ALTER TABLE sources ADD COLUMN IF NOT EXISTS properties JSONB NOT NULL DEFAULT '{}';
ALTER TABLE events ADD COLUMN IF NOT EXISTS origin TEXT NOT NULL DEFAULT '';
