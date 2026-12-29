package postgres

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

// VectorIndex implements store.VectorIndex backed by PostgreSQL with pgvector.
// Vectors are stored in the native pgvector embedding column for SQL cosine
// similarity search (`<=>`) alongside raw float32 bytes for lossless export.
type VectorIndex struct {
	pool *pgxpool.Pool
}

// NewVectorIndex returns a VectorIndex backed by the given connection pool.
func NewVectorIndex(pool *pgxpool.Pool) *VectorIndex {
	return &VectorIndex{pool: pool}
}

func (v *VectorIndex) Index(ctx context.Context, entry core.VectorEntry) error {
	if entry.ID == uuid.Nil {
		entry.ID = uuid.New()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now()
	}

	vecBytes := float32sToBytes(entry.Vector)
	var pgVec any
	if s := formatPGVector(entry.Vector); s != "" {
		pgVec = s
	}

	_, err := v.pool.Exec(ctx, `
		INSERT INTO vector_entries (id, namespace, node_id, vector, embedding, text, model_id, created_at)
		VALUES ($1, $2, $3, $4, $5::vector, $6, $7, $8)
		ON CONFLICT (id) DO UPDATE SET
			vector = EXCLUDED.vector,
			embedding = EXCLUDED.embedding,
			text = EXCLUDED.text,
			model_id = EXCLUDED.model_id
		WHERE vector_entries.namespace = EXCLUDED.namespace
	`, entry.ID, entry.Namespace, entry.NodeID, vecBytes, pgVec, entry.Text, entry.ModelID, entry.CreatedAt)
	return err
}

func (v *VectorIndex) Delete(ctx context.Context, ns string, id uuid.UUID) error {
	_, err := v.pool.Exec(ctx, "DELETE FROM vector_entries WHERE id = $1 AND namespace = $2", id, ns)
	return err
}

// DeleteByNodeID removes all vector entries associated with nodeID in ns.
func (v *VectorIndex) DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error) {
	tag, err := v.pool.Exec(ctx, "DELETE FROM vector_entries WHERE node_id = $1 AND namespace = $2", nodeID, ns)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ExportVectors returns the latest persisted vector per node_id in ns.
func (v *VectorIndex) ExportVectors(ctx context.Context, ns string) (map[uuid.UUID][]float32, error) {
	rows, err := v.pool.Query(ctx, `
		SELECT DISTINCT ON (node_id) node_id, vector
		FROM vector_entries
		WHERE namespace = $1 AND node_id IS NOT NULL
		ORDER BY node_id, created_at DESC
	`, ns)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[uuid.UUID][]float32)
	for rows.Next() {
		var nodeID uuid.UUID
		var vecBytes []byte
		if err := rows.Scan(&nodeID, &vecBytes); err != nil {
			return nil, err
		}
		if vec := bytesToFloat32s(vecBytes); len(vec) > 0 {
			out[nodeID] = vec
		}
	}
	return out, rows.Err()
}

func (v *VectorIndex) Search(ctx context.Context, q store.VectorQuery) ([]core.ScoredNode, error) {
	if len(q.Vector) == 0 || !hasNonZeroFinite(q.Vector) {
		return nil, nil
	}
	qVecStr := formatPGVector(q.Vector)
	if qVecStr == "" {
		return nil, nil
	}

	asOf := q.AsOf
	if asOf.IsZero() {
		asOf = time.Now()
	}
	topK := q.TopK
	if topK <= 0 {
		topK = 20
	}
	labels := q.Labels
	if labels == nil {
		labels = []string{}
	}
	skipCurrentFilter := !q.KnownAt.IsZero()

	type candidate struct {
		id         string
		node       core.Node
		similarity float64
	}
	var candidates []candidate

	// Primary path: push cosine similarity and top-K ranking into PostgreSQL
	// using pgvector's <=> operator so large namespaces do not stream all rows.
	rows, err := v.pool.Query(ctx, `
		SELECT ve.id, ve.namespace, ve.node_id, ve.text, ve.model_id, ve.created_at,
		       (1.0 - (ve.embedding <=> $2::vector)) AS similarity,
		       n.id, n.namespace, n.labels, n.properties, n.model_id, n.fingerprint, n.valid_from, n.valid_until, n.tx_time, n.confidence, n.version
		FROM vector_entries ve
		LEFT JOIN LATERAL (
			SELECT * FROM nodes
			WHERE namespace = ve.namespace AND id = ve.node_id
			ORDER BY version DESC LIMIT 1
		) n ON TRUE
		WHERE ve.namespace = $1
		  AND ve.embedding IS NOT NULL
		  AND vector_dims(ve.embedding) = $3
		  AND (
			$4::boolean
			OR n.id IS NULL
			OR (
				n.valid_from <= $5
				AND (n.valid_until IS NULL OR n.valid_until > $5)
				AND (cardinality($6::text[]) = 0 OR n.labels @> $6::text[])
			)
		  )
		ORDER BY ve.embedding <=> $2::vector ASC
		LIMIT $7
	`, q.Namespace, qVecStr, len(q.Vector), skipCurrentFilter, asOf, labels, topK)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var (
			veID, veNS, veText, veModel string
			veNodeID                    *uuid.UUID
			veCreatedAt                 time.Time
			sim                         *float64
			nID                         *uuid.UUID
			nNS                         *string
			nLabels                     []string
			nProps                      []byte
			nModelID                    *string
			nFingerprint                *string
			nValidFrom                  *time.Time
			nValidUntil                 *time.Time
			nTxTime                     *time.Time
			nConfidence                 *float64
			nVersion                    *uint64
		)

		err := rows.Scan(
			&veID, &veNS, &veNodeID, &veText, &veModel, &veCreatedAt, &sim,
			&nID, &nNS, &nLabels, &nProps, &nModelID, &nFingerprint, &nValidFrom, &nValidUntil, &nTxTime, &nConfidence, &nVersion,
		)
		if err != nil {
			return nil, err
		}
		if sim == nil || math.IsNaN(*sim) || math.IsInf(*sim, 0) || *sim <= 0 {
			continue
		}

		node := buildVectorNode(veNS, veText, nID, nNS, nLabels, nProps, nModelID, nFingerprint, nValidFrom, nValidUntil, nTxTime, nConfidence, nVersion)
		candidates = append(candidates, candidate{id: veID, node: node, similarity: *sim})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Backward-compatible fallback for legacy pre-006 rows whose pgvector
	// embedding column has not yet been backfilled. Returns 0 rows on normal DBs.
	legacyRows, err := v.pool.Query(ctx, `
		SELECT ve.id, ve.namespace, ve.node_id, ve.vector, ve.text, ve.model_id, ve.created_at,
		       n.id, n.namespace, n.labels, n.properties, n.model_id, n.fingerprint, n.valid_from, n.valid_until, n.tx_time, n.confidence, n.version
		FROM vector_entries ve
		LEFT JOIN LATERAL (
			SELECT * FROM nodes
			WHERE namespace = ve.namespace AND id = ve.node_id
			ORDER BY version DESC LIMIT 1
		) n ON TRUE
		WHERE ve.namespace = $1 AND ve.embedding IS NULL
	`, q.Namespace)
	if err != nil {
		return nil, err
	}
	defer legacyRows.Close()

	labelSet := sliceToSet(q.Labels)
	for legacyRows.Next() {
		var (
			veID, veNS, veText, veModel string
			veNodeID                    *uuid.UUID
			vecBytes                    []byte
			veCreatedAt                 time.Time
			nID                         *uuid.UUID
			nNS                         *string
			nLabels                     []string
			nProps                      []byte
			nModelID                    *string
			nFingerprint                *string
			nValidFrom                  *time.Time
			nValidUntil                 *time.Time
			nTxTime                     *time.Time
			nConfidence                 *float64
			nVersion                    *uint64
		)
		if err := legacyRows.Scan(
			&veID, &veNS, &veNodeID, &vecBytes, &veText, &veModel, &veCreatedAt,
			&nID, &nNS, &nLabels, &nProps, &nModelID, &nFingerprint, &nValidFrom, &nValidUntil, &nTxTime, &nConfidence, &nVersion,
		); err != nil {
			return nil, err
		}
		sim := core.CosineSimilarity(q.Vector, bytesToFloat32s(vecBytes))
		if sim <= 0 {
			continue
		}
		node := buildVectorNode(veNS, veText, nID, nNS, nLabels, nProps, nModelID, nFingerprint, nValidFrom, nValidUntil, nTxTime, nConfidence, nVersion)
		if nID != nil && q.KnownAt.IsZero() {
			if !node.IsValidAt(asOf) {
				continue
			}
			if len(labelSet) > 0 {
				allMatch := true
				for lbl := range labelSet {
					if !node.HasLabel(lbl) {
						allMatch = false
						break
					}
				}
				if !allMatch {
					continue
				}
			}
		}
		candidates = append(candidates, candidate{id: veID, node: node, similarity: sim})
	}
	if err := legacyRows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].similarity == candidates[j].similarity {
			return candidates[i].id < candidates[j].id
		}
		return candidates[i].similarity > candidates[j].similarity
	})
	if len(candidates) > topK {
		candidates = candidates[:topK]
	}

	out := make([]core.ScoredNode, len(candidates))
	for i, c := range candidates {
		out[i] = core.ScoredNode{
			Node:            c.node,
			Score:           c.similarity,
			SimilarityScore: c.similarity,
			RetrievalSource: "vector",
		}
	}
	return out, nil
}

func buildVectorNode(
	veNS, veText string,
	nID *uuid.UUID,
	nNS *string,
	nLabels []string,
	nProps []byte,
	nModelID, nFingerprint *string,
	nValidFrom, nValidUntil, nTxTime *time.Time,
	nConfidence *float64,
	nVersion *uint64,
) core.Node {
	if nID == nil {
		return core.Node{
			Namespace:  veNS,
			Properties: map[string]any{"text": veText},
		}
	}
	node := core.Node{
		ID:     *nID,
		Labels: nLabels,
	}
	if nNS != nil {
		node.Namespace = *nNS
	}
	if len(nProps) > 0 {
		_ = json.Unmarshal(nProps, &node.Properties)
	}
	if node.Properties == nil {
		node.Properties = make(map[string]any)
	}
	if nModelID != nil {
		node.ModelID = *nModelID
	}
	if nFingerprint != nil {
		node.Fingerprint = *nFingerprint
	}
	if nValidFrom != nil {
		node.ValidFrom = *nValidFrom
	}
	node.ValidUntil = nValidUntil
	if nTxTime != nil {
		node.TxTime = *nTxTime
	}
	if nConfidence != nil {
		node.Confidence = *nConfidence
	}
	if nVersion != nil {
		node.Version = *nVersion
	}
	return node
}

func formatPGVector(vec []float32) string {
	if len(vec) == 0 {
		return ""
	}
	var b strings.Builder
	b.Grow(len(vec)*10 + 2)
	b.WriteByte('[')
	for i, v := range vec {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return ""
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(strconv.FormatFloat(float64(v), 'g', -1, 32))
	}
	b.WriteByte(']')
	return b.String()
}

func hasNonZeroFinite(vec []float32) bool {
	nonZero := false
	for _, v := range vec {
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
		if v != 0 {
			nonZero = true
		}
	}
	return nonZero
}

// ─── helpers ──────────────────────────────────────────────────────────────────

func float32sToBytes(fs []float32) []byte {
	buf := make([]byte, len(fs)*4)
	for i, f := range fs {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
}

func bytesToFloat32s(b []byte) []float32 {
	n := len(b) / 4
	fs := make([]float32, n)
	for i := 0; i < n; i++ {
		fs[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return fs
}

func sliceToSet(ss []string) map[string]bool {
	if len(ss) == 0 {
		return nil
	}
	m := make(map[string]bool, len(ss))
	for _, s := range ss {
		m[s] = true
	}
	return m
}
