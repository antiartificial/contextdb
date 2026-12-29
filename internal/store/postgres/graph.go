package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

// GraphStore implements store.GraphStore backed by PostgreSQL.
type GraphStore struct {
	pool *pgxpool.Pool
}

// NewGraphStore returns a GraphStore backed by the given connection pool.
func NewGraphStore(pool *pgxpool.Pool) *GraphStore {
	return &GraphStore{pool: pool}
}

func (g *GraphStore) UpsertNode(ctx context.Context, n core.Node) error {
	if n.ID == uuid.Nil {
		n.ID = uuid.New()
	}
	if n.Labels == nil {
		n.Labels = []string{} // pgx encodes nil slice as SQL NULL, violating NOT NULL
	}
	if n.TxTime.IsZero() {
		n.TxTime = time.Now()
	}
	if n.ValidFrom.IsZero() {
		n.ValidFrom = n.TxTime
	}

	props, err := json.Marshal(n.Properties)
	if err != nil {
		return fmt.Errorf("marshal properties: %w", err)
	}

	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "node/"+n.Namespace+"/"+n.ID.String()); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO nodes (id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10,
			COALESCE((SELECT MAX(version) FROM nodes WHERE id = $1 AND namespace = $2), 0) + 1
		)
	`, n.ID, n.Namespace, n.Labels, props, n.ModelID, n.Fingerprint, n.ValidFrom, n.ValidUntil, n.TxTime, n.Confidence)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (g *GraphStore) UpsertNodeIfVersion(ctx context.Context, n core.Node, expectedVersion uint64) (bool, error) {
	if n.ID == uuid.Nil {
		return false, fmt.Errorf("conditional node update requires an ID")
	}
	if n.Labels == nil {
		n.Labels = []string{}
	}
	if n.TxTime.IsZero() {
		n.TxTime = time.Now()
	}
	if n.ValidFrom.IsZero() {
		n.ValidFrom = n.TxTime
	}
	props, err := json.Marshal(n.Properties)
	if err != nil {
		return false, err
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "node/"+n.Namespace+"/"+n.ID.String()); err != nil {
		return false, err
	}
	var version uint64
	var latestTxTime time.Time
	if err := tx.QueryRow(ctx, `SELECT version, tx_time FROM nodes WHERE namespace = $1 AND id = $2 ORDER BY version DESC LIMIT 1`, n.Namespace, n.ID).Scan(&version, &latestTxTime); err == pgx.ErrNoRows {
		return false, nil
	} else if err != nil {
		return false, err
	}
	if version != expectedVersion {
		return false, nil
	}
	if !n.TxTime.After(latestTxTime) {
		n.TxTime = latestTxTime.Add(time.Microsecond)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO nodes (id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
	`, n.ID, n.Namespace, n.Labels, props, n.ModelID, n.Fingerprint, n.ValidFrom, n.ValidUntil, n.TxTime, n.Confidence, expectedVersion+1)
	if err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (g *GraphStore) GetNode(ctx context.Context, ns string, id uuid.UUID) (*core.Node, error) {
	return g.scanNode(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM nodes WHERE namespace = $1 AND id = $2 ORDER BY version DESC LIMIT 1
	`, ns, id)
}

func (g *GraphStore) GetNodeByFingerprint(ctx context.Context, ns, fingerprint string) (*core.Node, error) {
	if fingerprint == "" {
		return nil, nil
	}
	return g.scanNode(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM (SELECT DISTINCT ON (id) * FROM nodes WHERE namespace = $1
		      ORDER BY id, version DESC) latest
		WHERE fingerprint = $2 AND valid_from <= now() AND (valid_until IS NULL OR valid_until > now())
		ORDER BY version DESC LIMIT 1
	`, ns, fingerprint)
}

func (g *GraphStore) SearchText(ctx context.Context, q store.TextQuery) ([]core.ScoredNode, error) {
	terms := store.LexicalTerms(q.Text)
	if len(terms) == 0 {
		return nil, nil
	}
	escapeLike := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	identifiers := store.QueryIdentifiers(q.Text)
	phrases := store.QuotedPhrases(q.Text)
	matchAll := len(identifiers) > 0 || len(phrases) > 0
	var patterns []string
	if matchAll {
		patterns = make([]string, 0, len(identifiers)+len(phrases))
		for _, id := range identifiers {
			patterns = append(patterns, "%"+escapeLike.Replace(id)+"%")
		}
		for _, phrase := range phrases {
			patterns = append(patterns, "%"+escapeLike.Replace(phrase)+"%")
		}
	} else {
		patterns = make([]string, 0, len(terms))
		for _, term := range terms {
			patterns = append(patterns, "%"+escapeLike.Replace(term)+"%")
		}
	}
	quantifier := "ANY"
	if matchAll {
		quantifier = "ALL"
	}
	rows, err := g.pool.Query(ctx, fmt.Sprintf(`
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM (SELECT DISTINCT ON (id) * FROM nodes
			WHERE namespace = $1 AND tx_time <= $2
			AND id IN (SELECT id FROM nodes WHERE namespace = $1
				AND lower(CASE
					WHEN jsonb_typeof(properties->'text') = 'string' THEN properties->>'text'
					WHEN jsonb_typeof(properties->'content') = 'string' THEN properties->>'content'
					ELSE '' END) LIKE %s($4))
			ORDER BY id, version DESC) latest
		WHERE valid_from <= $3 AND (valid_until IS NULL OR valid_until > $3)
	`, quantifier), q.Namespace, q.KnownAt, q.ValidAt, patterns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []core.Node
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return store.RankTextCandidates(nodes, q), nil
}

func (g *GraphStore) TouchNode(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, ns+"/"+id.String()); err != nil {
		return err
	}
	var prevTx time.Time
	if err := tx.QueryRow(ctx, `SELECT tx_time FROM nodes WHERE namespace = $1 AND id = $2 ORDER BY version DESC LIMIT 1`, ns, id).Scan(&prevTx); err == pgx.ErrNoRows {
		return fmt.Errorf("node %s not found in namespace %s", id, ns)
	} else if err != nil {
		return err
	}
	if !at.After(prevTx) {
		at = prevTx.Add(time.Microsecond)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO nodes (id, namespace, labels, properties, model_id, fingerprint,
			valid_from, valid_until, tx_time, confidence, version)
		SELECT id, namespace, labels, properties, model_id, fingerprint,
			valid_from, valid_until, $1, confidence, version + 1
		FROM nodes WHERE namespace = $2 AND id = $3
		ORDER BY version DESC LIMIT 1
	`, at, ns, id)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (g *GraphStore) AsOf(ctx context.Context, ns string, id uuid.UUID, t time.Time) (*core.Node, error) {
	return g.scanNode(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM nodes WHERE namespace = $1 AND id = $2
		AND valid_from <= $3 AND (valid_until IS NULL OR valid_until > $3)
		AND tx_time <= $3 ORDER BY version DESC LIMIT 1
	`, ns, id, t)
}

func (g *GraphStore) At(ctx context.Context, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error) {
	return g.scanNode(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM (
			SELECT * FROM nodes WHERE namespace = $1 AND id = $2 AND tx_time <= $4
			ORDER BY version DESC LIMIT 1
		) known
		WHERE valid_from <= $3 AND (valid_until IS NULL OR valid_until > $3)
	`, ns, id, validAt, knownAt)
}

func (g *GraphStore) History(ctx context.Context, ns string, id uuid.UUID) ([]core.Node, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM nodes WHERE namespace = $1 AND id = $2 ORDER BY version ASC
	`, ns, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []core.Node
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

func (g *GraphStore) UpsertEdge(ctx context.Context, e core.Edge) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.TxTime.IsZero() {
		e.TxTime = time.Now()
	}
	if e.ValidFrom.IsZero() {
		e.ValidFrom = e.TxTime
	}

	props, err := json.Marshal(e.Properties)
	if err != nil {
		return fmt.Errorf("marshal edge properties: %w", err)
	}

	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, e.Namespace+"/"+e.ID.String()); err != nil {
		return err
	}
	var previousTx time.Time
	if err := tx.QueryRow(ctx, `SELECT tx_time FROM edges WHERE namespace = $1 AND id = $2`, e.Namespace, e.ID).Scan(&previousTx); err == nil {
		if !e.TxTime.After(previousTx) {
			e.TxTime = previousTx.Add(time.Microsecond)
		}
	} else if err != pgx.ErrNoRows {
		return err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO edges (id, namespace, src, dst, type, weight, properties, valid_from, valid_until, tx_time, invalidated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (id) DO UPDATE SET
			src = EXCLUDED.src,
			dst = EXCLUDED.dst,
			type = EXCLUDED.type,
			weight = EXCLUDED.weight,
			properties = EXCLUDED.properties,
			valid_from = EXCLUDED.valid_from,
			valid_until = EXCLUDED.valid_until,
			invalidated_at = EXCLUDED.invalidated_at,
			tx_time = EXCLUDED.tx_time
		WHERE edges.namespace = EXCLUDED.namespace
	`, e.ID, e.Namespace, e.Src, e.Dst, e.Type, e.Weight, props,
		e.ValidFrom, e.ValidUntil, e.TxTime, e.InvalidatedAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("edge %s belongs to another namespace", e.ID)
	}
	if err := insertEdgeVersion(ctx, tx, e.Namespace, e.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (g *GraphStore) InvalidateEdge(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, ns+"/"+id.String()); err != nil {
		return err
	}
	var previousTx time.Time
	if err := tx.QueryRow(ctx, `SELECT tx_time FROM edges WHERE namespace = $1 AND id = $2`, ns, id).Scan(&previousTx); err == pgx.ErrNoRows {
		return fmt.Errorf("edge %s not found in namespace %s", id, ns)
	} else if err != nil {
		return err
	}
	transactionAt := at
	if !transactionAt.After(previousTx) {
		transactionAt = previousTx.Add(time.Microsecond)
	}
	tag, err := tx.Exec(ctx, `
		UPDATE edges SET invalidated_at = $1, tx_time = $4 WHERE id = $2 AND namespace = $3
	`, at, id, ns, transactionAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("edge %s not found in namespace %s", id, ns)
	}
	if err := insertEdgeVersion(ctx, tx, ns, id); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func insertEdgeVersion(ctx context.Context, tx pgx.Tx, ns string, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO edge_versions (id, namespace, version, src, dst, type, weight, properties,
		                           valid_from, valid_until, tx_time, invalidated_at)
		SELECT e.id, e.namespace,
		       COALESCE((SELECT MAX(version) FROM edge_versions WHERE namespace = $1 AND id = $2), 0) + 1,
		       e.src, e.dst, e.type, e.weight, e.properties,
		       e.valid_from, e.valid_until, e.tx_time, e.invalidated_at
		FROM edges e WHERE e.namespace = $1 AND e.id = $2
	`, ns, id)
	return err
}

func (g *GraphStore) GetEdges(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return g.EdgesFrom(ctx, ns, nodeID, nil)
}

func (g *GraphStore) GetEdgesTo(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return g.EdgesTo(ctx, ns, nodeID, nil)
}

func (g *GraphStore) EdgesFrom(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return g.queryEdges(ctx, ns, nodeID, edgeTypes, "src")
}

func (g *GraphStore) EdgesTo(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return g.queryEdges(ctx, ns, nodeID, edgeTypes, "dst")
}

func (g *GraphStore) queryEdges(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string, direction string) ([]core.Edge, error) {
	query := fmt.Sprintf(`
		SELECT id, namespace, src, dst, type, weight, properties, valid_from, valid_until, tx_time, invalidated_at
		FROM edges
		WHERE namespace = $1 AND %s = $2
		  AND (invalidated_at IS NULL OR invalidated_at > now())
		  AND valid_from <= now()
		  AND (valid_until IS NULL OR valid_until > now())
	`, direction)

	var rows pgx.Rows
	var err error
	if len(edgeTypes) > 0 {
		query += " AND type = ANY($3)"
		rows, err = g.pool.Query(ctx, query, ns, nodeID, edgeTypes)
	} else {
		rows, err = g.pool.Query(ctx, query, ns, nodeID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var edges []core.Edge
	for rows.Next() {
		e, err := scanEdgeRow(rows)
		if err != nil {
			return nil, err
		}
		edges = append(edges, e)
	}
	return edges, rows.Err()
}

func (g *GraphStore) Walk(ctx context.Context, q store.WalkQuery) ([]core.Node, error) {
	asOf := q.AsOf
	if asOf.IsZero() {
		asOf = time.Now()
	}
	knownAt := q.KnownAt
	if knownAt.IsZero() {
		knownAt = time.Now()
	}
	maxDepth := q.MaxDepth
	if maxDepth <= 0 {
		maxDepth = 3
	}

	query := `
		WITH RECURSIVE walk AS (
			SELECT n.id, n.namespace, n.labels, n.properties, n.model_id, n.fingerprint,
				   n.valid_from, n.valid_until, n.tx_time, n.confidence, n.version,
				   0 AS depth, ARRAY[n.id] AS path
			FROM nodes n
			WHERE n.namespace = $1
			  AND n.id = ANY($2)
			  AND n.valid_from <= $3
			  AND (n.valid_until IS NULL OR n.valid_until > $3)
			  AND n.version = (SELECT MAX(version) FROM nodes WHERE id = n.id AND namespace = n.namespace AND tx_time <= $7)

			UNION ALL

			SELECT n2.id, n2.namespace, n2.labels, n2.properties, n2.model_id, n2.fingerprint,
				   n2.valid_from, n2.valid_until, n2.tx_time, n2.confidence, n2.version,
				   w.depth + 1, w.path || n2.id
			FROM walk w
			JOIN edge_versions e ON e.namespace = $1 AND e.src = w.id
				AND e.version = (SELECT MAX(version) FROM edge_versions
				                 WHERE namespace = e.namespace AND id = e.id AND tx_time <= $7)
				AND (e.invalidated_at IS NULL OR e.invalidated_at > $3 OR e.invalidated_at > $7)
				AND e.tx_time <= $7
				AND e.valid_from <= $3
				AND (e.valid_until IS NULL OR e.valid_until > $3)
				AND ($4::text[] IS NULL OR e.type = ANY($4))
				AND e.weight >= $5
			JOIN nodes n2 ON n2.namespace = $1 AND n2.id = e.dst
				AND n2.valid_from <= $3
				AND (n2.valid_until IS NULL OR n2.valid_until > $3)
				AND n2.version = (SELECT MAX(version) FROM nodes WHERE id = n2.id AND namespace = n2.namespace AND tx_time <= $7)
			WHERE w.depth < ($6 - 1) AND NOT (n2.id = ANY(w.path))
		)
		SELECT DISTINCT ON (id) id, namespace, labels, properties, model_id, fingerprint,
			   valid_from, valid_until, tx_time, confidence, version
		FROM walk ORDER BY id, depth
	`

	var edgeTypes []string
	if len(q.EdgeTypes) > 0 {
		edgeTypes = q.EdgeTypes
	}

	rows, err := g.pool.Query(ctx, query, q.Namespace, q.SeedIDs, asOf, edgeTypes, q.MinWeight, maxDepth, knownAt)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var nodes []core.Node
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, n)
	}
	return nodes, rows.Err()
}

func (g *GraphStore) RetractNode(ctx context.Context, ns string, id uuid.UUID, reason string, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	tx, err := g.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, ns+"/"+id.String()); err != nil {
		return err
	}
	var prevTx time.Time
	if err := tx.QueryRow(ctx, `SELECT tx_time FROM nodes WHERE namespace = $1 AND id = $2 ORDER BY version DESC LIMIT 1`, ns, id).Scan(&prevTx); err == pgx.ErrNoRows {
		return fmt.Errorf("node %s not found in namespace %s", id, ns)
	} else if err != nil {
		return err
	}
	txAt := at
	if !txAt.After(prevTx) {
		txAt = prevTx.Add(time.Microsecond)
	}

	tag, err := tx.Exec(ctx, `
		INSERT INTO nodes (id, namespace, labels, properties, model_id, fingerprint,
			valid_from, valid_until, tx_time, confidence, version)
		SELECT id, namespace, labels, properties, model_id, fingerprint,
			valid_from, $1, $4, confidence, version + 1
		FROM nodes WHERE namespace = $2 AND id = $3
		ORDER BY version DESC LIMIT 1
	`, at, ns, id, txAt)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("node %s not found in namespace %s", id, ns)
	}

	retractionEdge := core.Edge{
		ID:         uuid.New(),
		Namespace:  ns,
		Src:        id,
		Dst:        id,
		Type:       core.EdgeRetracted,
		Weight:     1.0,
		Properties: map[string]any{"reason": reason},
		ValidFrom:  at,
		TxTime:     txAt,
	}

	props, err := json.Marshal(retractionEdge.Properties)
	if err != nil {
		return fmt.Errorf("marshal edge properties: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO edges (id, namespace, src, dst, type, weight, properties, valid_from, valid_until, tx_time, invalidated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		ON CONFLICT (id) DO UPDATE SET
			weight = EXCLUDED.weight,
			properties = EXCLUDED.properties,
			invalidated_at = EXCLUDED.invalidated_at
	`, retractionEdge.ID, retractionEdge.Namespace, retractionEdge.Src, retractionEdge.Dst,
		retractionEdge.Type, retractionEdge.Weight, props,
		retractionEdge.ValidFrom, retractionEdge.ValidUntil, retractionEdge.TxTime, retractionEdge.InvalidatedAt)
	if err != nil {
		return err
	}
	if err := insertEdgeVersion(ctx, tx, ns, retractionEdge.ID); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

func (g *GraphStore) UpsertSource(ctx context.Context, s core.Source) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	if s.Labels == nil {
		s.Labels = []string{} // pgx encodes nil slice as SQL NULL, violating NOT NULL
	}
	s.UpdatedAt = time.Now()
	props, err := json.Marshal(s.Properties)
	if err != nil || s.Properties == nil {
		props = []byte("{}")
	}

	_, err = g.pool.Exec(ctx, `
		INSERT INTO sources (id, namespace, external_id, labels, properties, alpha, beta,
			claims_asserted, claims_validated, claims_refuted, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		ON CONFLICT (namespace, external_id) DO UPDATE SET
			labels = EXCLUDED.labels,
			properties = EXCLUDED.properties,
			alpha = EXCLUDED.alpha,
			beta = EXCLUDED.beta,
			claims_asserted = EXCLUDED.claims_asserted,
			claims_validated = EXCLUDED.claims_validated,
			claims_refuted = EXCLUDED.claims_refuted,
			updated_at = EXCLUDED.updated_at
	`, s.ID, s.Namespace, s.ExternalID, s.Labels, props, s.Alpha, s.Beta,
		s.ClaimsAsserted, s.ClaimsValidated, s.ClaimsRefuted, s.CreatedAt, s.UpdatedAt)
	return err
}

func (g *GraphStore) GetSourceByExternalID(ctx context.Context, ns, externalID string) (*core.Source, error) {
	row := g.pool.QueryRow(ctx, `
		SELECT id, namespace, external_id, labels, properties, alpha, beta,
			claims_asserted, claims_validated, claims_refuted, created_at, updated_at
		FROM sources WHERE namespace = $1 AND external_id = $2
	`, ns, externalID)

	var s core.Source
	var props []byte
	err := row.Scan(&s.ID, &s.Namespace, &s.ExternalID, &s.Labels, &props, &s.Alpha, &s.Beta,
		&s.ClaimsAsserted, &s.ClaimsValidated, &s.ClaimsRefuted, &s.CreatedAt, &s.UpdatedAt)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(props) > 0 {
		_ = json.Unmarshal(props, &s.Properties)
	}
	return &s, nil
}

func (g *GraphStore) AllNodes(ctx context.Context, ns string) ([]core.Node, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT DISTINCT ON (id) id, namespace, labels, properties, model_id, fingerprint,
			valid_from, valid_until, tx_time, confidence, version
		FROM nodes WHERE namespace = $1
		ORDER BY id, version DESC
	`, ns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Node
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (g *GraphStore) AllEdges(ctx context.Context, ns string) ([]core.Edge, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT id, namespace, src, dst, type, weight, properties, valid_from, valid_until, tx_time, invalidated_at
		FROM edges WHERE namespace = $1
	`, ns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Edge
	for rows.Next() {
		var e core.Edge
		var props []byte
		if err := rows.Scan(&e.ID, &e.Namespace, &e.Src, &e.Dst, &e.Type, &e.Weight, &props, &e.ValidFrom, &e.ValidUntil, &e.TxTime, &e.InvalidatedAt); err != nil {
			return nil, err
		}
		if len(props) > 0 {
			_ = json.Unmarshal(props, &e.Properties)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (g *GraphStore) AllSources(ctx context.Context, ns string) ([]core.Source, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT id, namespace, external_id, labels, properties, alpha, beta,
			claims_asserted, claims_validated, claims_refuted, created_at, updated_at
		FROM sources WHERE namespace = $1
	`, ns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.Source
	for rows.Next() {
		var s core.Source
		var props []byte
		if err := rows.Scan(&s.ID, &s.Namespace, &s.ExternalID, &s.Labels, &props, &s.Alpha, &s.Beta,
			&s.ClaimsAsserted, &s.ClaimsValidated, &s.ClaimsRefuted, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		if len(props) > 0 {
			_ = json.Unmarshal(props, &s.Properties)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (g *GraphStore) UpdateCredibility(ctx context.Context, ns string, id uuid.UUID, delta float64) error {
	// Align Beta distribution scaling with memory and Badger stores (delta*10, clamped >= 1).
	var q string
	scaled := delta * 10
	if scaled >= 0 {
		q = `UPDATE sources SET alpha = GREATEST(1.0, alpha + $1), updated_at = now() WHERE namespace = $2 AND id = $3`
	} else {
		q = `UPDATE sources SET beta = GREATEST(1.0, beta + $1), updated_at = now() WHERE namespace = $2 AND id = $3`
		scaled = -scaled
	}
	tag, err := g.pool.Exec(ctx, q, scaled, ns, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("source %s not found", id)
	}
	return nil
}

func (g *GraphStore) Diff(ctx context.Context, ns string, t1, t2 time.Time) ([]store.NodeDiff, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint, valid_from, valid_until, tx_time, confidence, version
		FROM nodes
		WHERE namespace = $1 AND tx_time > $2 AND tx_time <= $3
		ORDER BY tx_time
	`, ns, t1, t2)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var diffs []store.NodeDiff
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		change := store.DiffAdded
		if n.Version > 1 {
			change = store.DiffModified
		}
		if n.ValidUntil != nil && !n.ValidUntil.After(t2) {
			change = store.DiffRemoved
		}
		diffs = append(diffs, store.NodeDiff{Node: n, Change: change})
	}
	return diffs, rows.Err()
}

func (g *GraphStore) ValidAt(ctx context.Context, ns string, t time.Time, labels []string) ([]core.Node, error) {
	rows, err := g.pool.Query(ctx, `
		SELECT id, namespace, labels, properties, model_id, fingerprint,
		       valid_from, valid_until, tx_time, confidence, version
		FROM (SELECT DISTINCT ON (id) * FROM nodes WHERE namespace = $1
		      ORDER BY id, version DESC) latest
		WHERE valid_from <= $2 AND (valid_until IS NULL OR valid_until > $2)
	`, ns, t)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []core.Node
	for rows.Next() {
		n, err := scanNodeRow(rows)
		if err != nil {
			return nil, err
		}
		if len(labels) > 0 {
			skip := false
			for _, l := range labels {
				if !n.HasLabel(l) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}
		}
		result = append(result, n)
	}
	return result, rows.Err()
}

// ─── scan helpers ─────────────────────────────────────────────────────────────

func (g *GraphStore) scanNode(ctx context.Context, query string, args ...any) (*core.Node, error) {
	row := g.pool.QueryRow(ctx, query, args...)
	n, err := scanSingleNodeRow(row)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func scanSingleNodeRow(row pgx.Row) (core.Node, error) {
	var n core.Node
	var props []byte
	err := row.Scan(&n.ID, &n.Namespace, &n.Labels, &props, &n.ModelID, &n.Fingerprint,
		&n.ValidFrom, &n.ValidUntil, &n.TxTime, &n.Confidence, &n.Version)
	if err != nil {
		return n, err
	}
	if len(props) > 0 {
		if err := json.Unmarshal(props, &n.Properties); err != nil {
			return n, err
		}
	}
	if n.Properties == nil {
		n.Properties = make(map[string]any)
	}
	return n, nil
}

func scanNodeRow(rows pgx.Rows) (core.Node, error) {
	var n core.Node
	var props []byte
	err := rows.Scan(&n.ID, &n.Namespace, &n.Labels, &props, &n.ModelID, &n.Fingerprint,
		&n.ValidFrom, &n.ValidUntil, &n.TxTime, &n.Confidence, &n.Version)
	if err != nil {
		return n, err
	}
	if len(props) > 0 {
		if err := json.Unmarshal(props, &n.Properties); err != nil {
			return n, err
		}
	}
	if n.Properties == nil {
		n.Properties = make(map[string]any)
	}
	return n, nil
}

func scanEdgeRow(rows pgx.Rows) (core.Edge, error) {
	var e core.Edge
	var props []byte
	err := rows.Scan(&e.ID, &e.Namespace, &e.Src, &e.Dst, &e.Type, &e.Weight,
		&props, &e.ValidFrom, &e.ValidUntil, &e.TxTime, &e.InvalidatedAt)
	if err != nil {
		return e, err
	}
	if len(props) > 0 {
		if err := json.Unmarshal(props, &e.Properties); err != nil {
			return e, err
		}
	}
	if e.Properties == nil {
		e.Properties = make(map[string]any)
	}
	return e, nil
}
