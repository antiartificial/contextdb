package postgres

import (
	"context"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antiartificial/contextdb/internal/store"
)

// NewReplicaLagProbe returns a LagProbeFunc that measures PostgreSQL streaming
// replication replay lag on pool in seconds. On a primary node or an idle
// caught-up replica, the returned lag is zero.
func NewReplicaLagProbe(pool *pgxpool.Pool) store.LagProbeFunc {
	return func(ctx context.Context) (time.Duration, error) {
		var lagSeconds float64
		err := pool.QueryRow(ctx, `
			SELECT CASE
				WHEN NOT pg_is_in_recovery() THEN 0.0::double precision
				WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0.0::double precision
				ELSE GREATEST(0.0::double precision, COALESCE(EXTRACT(EPOCH FROM (now() - pg_last_xact_replay_timestamp())), 0.0)::double precision)
			END
		`).Scan(&lagSeconds)
		if err != nil {
			return 0, err
		}
		if math.IsNaN(lagSeconds) || lagSeconds <= 0 {
			return 0, nil
		}
		return time.Duration(lagSeconds * float64(time.Second)), nil
	}
}
