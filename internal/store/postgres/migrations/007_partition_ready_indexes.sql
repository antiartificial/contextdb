-- contextdb:no-tx
-- Partition-ready time-series indexes for high-volume multi-tenant deployments.
-- Supports fast range scans, incremental exports (--since), and online cutover
-- to declarative RANGE (tx_time) / LIST (namespace) table partitioning.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_events_tx_time_brin
    ON events USING brin (tx_time);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_events_ns_tx_time_desc
    ON events (namespace, tx_time DESC);
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_nodes_ns_tx_time_desc
    ON nodes (namespace, tx_time DESC);
