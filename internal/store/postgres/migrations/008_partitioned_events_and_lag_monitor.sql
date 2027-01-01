-- Declarative partitioning tables for multi-node Scaled Mode and replica-lag monitor function.
-- Existing unpartitioned tables remain intact for zero-downtime upgrades; operators can
-- cut over high-volume event logs to RANGE (tx_time) and nodes to HASH (namespace) partitions.

CREATE TABLE IF NOT EXISTS events_partitioned (
    id          UUID        NOT NULL,
    namespace   TEXT        NOT NULL,
    type        TEXT        NOT NULL,
    payload     JSONB       NOT NULL DEFAULT '{}',
    tx_time     TIMESTAMPTZ NOT NULL DEFAULT now(),
    processed   BOOLEAN     NOT NULL DEFAULT FALSE,
    PRIMARY KEY (id, tx_time)
) PARTITION BY RANGE (tx_time);

CREATE TABLE IF NOT EXISTS events_partitioned_default
    PARTITION OF events_partitioned DEFAULT;

CREATE INDEX IF NOT EXISTS idx_events_partitioned_ns_tx_time
    ON events_partitioned (namespace, tx_time DESC);

CREATE OR REPLACE FUNCTION contextdb_ensure_events_partition(month_start TIMESTAMPTZ)
RETURNS TEXT
LANGUAGE plpgsql
AS $$
DECLARE
    p_start TIMESTAMPTZ := date_trunc('month', month_start);
    p_end   TIMESTAMPTZ := date_trunc('month', month_start) + INTERVAL '1 month';
    p_name  TEXT        := 'events_partitioned_' || to_char(p_start AT TIME ZONE 'UTC', 'YYYY_MM');
BEGIN
    EXECUTE format(
        'CREATE TABLE IF NOT EXISTS %I PARTITION OF events_partitioned FOR VALUES FROM (%L) TO (%L)',
        p_name, p_start, p_end
    );
    RETURN p_name;
END;
$$;

CREATE TABLE IF NOT EXISTS nodes_partitioned (
    id          UUID        NOT NULL,
    namespace   TEXT        NOT NULL,
    labels      TEXT[]      NOT NULL DEFAULT '{}',
    properties  JSONB       NOT NULL DEFAULT '{}',
    vector      BYTEA,
    model_id    TEXT        NOT NULL DEFAULT '',
    fingerprint TEXT        NOT NULL DEFAULT '',
    valid_from  TIMESTAMPTZ NOT NULL,
    valid_until TIMESTAMPTZ,
    tx_time     TIMESTAMPTZ NOT NULL DEFAULT now(),
    confidence  DOUBLE PRECISION NOT NULL DEFAULT 0.5,
    version     BIGINT      NOT NULL DEFAULT 1,
    PRIMARY KEY (namespace, id, version)
) PARTITION BY HASH (namespace);

CREATE TABLE IF NOT EXISTS nodes_partitioned_p0 PARTITION OF nodes_partitioned FOR VALUES WITH (MODULUS 4, REMAINDER 0);
CREATE TABLE IF NOT EXISTS nodes_partitioned_p1 PARTITION OF nodes_partitioned FOR VALUES WITH (MODULUS 4, REMAINDER 1);
CREATE TABLE IF NOT EXISTS nodes_partitioned_p2 PARTITION OF nodes_partitioned FOR VALUES WITH (MODULUS 4, REMAINDER 2);
CREATE TABLE IF NOT EXISTS nodes_partitioned_p3 PARTITION OF nodes_partitioned FOR VALUES WITH (MODULUS 4, REMAINDER 3);

CREATE INDEX IF NOT EXISTS idx_nodes_partitioned_ns_tx_time
    ON nodes_partitioned (namespace, tx_time DESC);

CREATE OR REPLACE FUNCTION contextdb_replica_lag_seconds()
RETURNS DOUBLE PRECISION
LANGUAGE sql
STABLE
AS $$
    SELECT CASE
        WHEN NOT pg_is_in_recovery() THEN 0.0::double precision
        WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0.0::double precision
        ELSE GREATEST(0.0::double precision, COALESCE(EXTRACT(EPOCH FROM (now() - pg_last_xact_replay_timestamp())), 0.0)::double precision)
    END;
$$;
