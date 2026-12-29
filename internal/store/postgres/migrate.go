package postgres

import (
	"context"
	"embed"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antiartificial/contextdb/internal/buildinfo"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Migrator applies SQL migrations to the database.
type Migrator struct {
	pool *pgxpool.Pool
}

// NewMigrator returns a migrator for the given pool.
func NewMigrator(pool *pgxpool.Pool) *Migrator {
	return &Migrator{pool: pool}
}

// AvailableMigrations returns the embedded Postgres schema migrations.
func AvailableMigrations() []buildinfo.Migration {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})
	out := make([]buildinfo.Migration, 0, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".sql") {
			continue
		}
		version, label, ok := parseMigrationName(name)
		if !ok {
			continue
		}
		out = append(out, buildinfo.Migration{Version: version, Name: label})
	}
	return out
}

const migratorAdvisoryLockKey int64 = 7701001

// Up applies all pending migrations under a Postgres advisory lock so
// concurrent replicas serialize schema upgrades safely.
func (m *Migrator) Up(ctx context.Context) error {
	conn, err := m.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire migration connection: %w", err)
	}
	defer conn.Release()

	// Use pg_try_advisory_lock in a short poll loop rather than blocking
	// pg_advisory_lock so waiting sessions do not hold an open virtualxid
	// that deadlocks with CREATE INDEX CONCURRENTLY.
	for {
		var locked bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", migratorAdvisoryLockKey).Scan(&locked); err != nil {
			return fmt.Errorf("acquire migration advisory lock: %w", err)
		}
		if locked {
			break
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("acquire migration advisory lock: %w", ctx.Err())
		case <-time.After(25 * time.Millisecond):
		}
	}
	defer func() {
		_, _ = conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migratorAdvisoryLockKey)
	}()

	// ensure schema_migrations table
	if _, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)
	`); err != nil {
		return fmt.Errorf("create migrations table: %w", err)
	}

	var current int
	if err := conn.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&current); err != nil {
		return fmt.Errorf("read migration version: %w", err)
	}

	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return fmt.Errorf("read migrations dir: %w", err)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".sql") {
			continue
		}

		version, _, ok := parseMigrationName(name)
		if !ok {
			continue
		}
		if version <= current {
			continue
		}

		rawSQL, err := migrations.ReadFile("migrations/" + name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", name, err)
		}
		sqlText := string(rawSQL)

		if isNonTransactionalMigration(sqlText) {
			for _, stmt := range splitSQLStatements(sqlText) {
				if _, err := conn.Exec(ctx, stmt); err != nil {
					return fmt.Errorf("apply %s: %w", name, err)
				}
			}
			if _, err := conn.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING", version); err != nil {
				return fmt.Errorf("record %s: %w", name, err)
			}
			continue
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return fmt.Errorf("begin tx for %s: %w", name, err)
		}

		if _, err := tx.Exec(ctx, sqlText); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", version); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("record %s: %w", name, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return fmt.Errorf("commit %s: %w", name, err)
		}
	}
	return nil
}

func isNonTransactionalMigration(sqlText string) bool {
	firstLine, _, _ := strings.Cut(strings.TrimSpace(sqlText), "\n")
	return strings.EqualFold(strings.TrimSpace(firstLine), "-- contextdb:no-tx")
}

func splitSQLStatements(sqlText string) []string {
	var out []string
	var cur strings.Builder
	inSingle := false
	inLineComment := false
	for i := 0; i < len(sqlText); i++ {
		ch := sqlText[i]
		if inLineComment {
			cur.WriteByte(ch)
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if !inSingle && ch == '-' && i+1 < len(sqlText) && sqlText[i+1] == '-' {
			inLineComment = true
			cur.WriteByte(ch)
			continue
		}
		if ch == '\'' {
			if inSingle && i+1 < len(sqlText) && sqlText[i+1] == '\'' {
				cur.WriteByte(ch)
				cur.WriteByte(sqlText[i+1])
				i++
				continue
			}
			inSingle = !inSingle
		}
		if ch == ';' && !inSingle {
			if stmt := strings.TrimSpace(cur.String()); stmt != "" {
				out = append(out, stmt)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(ch)
	}
	if stmt := strings.TrimSpace(cur.String()); stmt != "" {
		out = append(out, stmt)
	}
	return out
}

func parseMigrationName(name string) (int, string, bool) {
	if len(name) < len("001_.sql") || !strings.HasSuffix(name, ".sql") {
		return 0, "", false
	}
	version, err := strconv.Atoi(name[:3])
	if err != nil || name[3] != '_' {
		return 0, "", false
	}
	label := strings.TrimSuffix(name[4:], ".sql")
	return version, label, true
}

// Version returns the highest applied migration version.
func (m *Migrator) Version(ctx context.Context) (int, error) {
	var v int
	err := m.pool.QueryRow(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&v)
	if err != nil {
		// table may not exist yet
		return 0, nil
	}
	return v, nil
}
