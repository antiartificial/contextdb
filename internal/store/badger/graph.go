package badger

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	badgerdb "github.com/dgraph-io/badger/v4"
	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

// Key prefixes for graph data in BadgerDB.
const (
	prefixNode        = "n/"
	prefixNodeLatest  = "n-latest/"
	prefixEdge        = "e/"
	prefixEdgeHistory = "e-history/"
	prefixEdgeCount   = "e-count/"
	prefixEdgeSrc     = "ei-src/"
	prefixEdgeDst     = "ei-dst/"
	prefixSource      = "s/"
	prefixFingerprint = "fp/"
)

// GraphStore implements store.GraphStore backed by BadgerDB.
type GraphStore struct {
	db *badgerdb.DB
}

// NewGraphStore returns a GraphStore backed by the given BadgerDB instance.
func NewGraphStore(db *badgerdb.DB) *GraphStore {
	return &GraphStore{db: db}
}

func nodeKey(ns string, id uuid.UUID, version uint64) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/%08d", prefixNode, ns, id, version))
}

func nodeLatestKey(ns string, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s", prefixNodeLatest, ns, id))
}

func nodePrefix(ns string, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/", prefixNode, ns, id))
}

func edgeKey(ns string, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s", prefixEdge, ns, id))
}

func edgeHistoryPrefix(ns string, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/", prefixEdgeHistory, ns, id))
}

func edgeHistoryKey(ns string, id uuid.UUID, version uint64) []byte {
	return []byte(fmt.Sprintf("%s%020d", edgeHistoryPrefix(ns, id), version))
}

func edgeCountKey(ns string, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s", prefixEdgeCount, ns, id))
}

func appendEdgeVersion(txn *badgerdb.Txn, e core.Edge) error {
	var count uint64
	item, err := txn.Get(edgeCountKey(e.Namespace, e.ID))
	if err == nil {
		if err := item.Value(func(value []byte) error {
			if len(value) != 8 {
				return fmt.Errorf("invalid edge version counter")
			}
			count = binary.BigEndian.Uint64(value)
			return nil
		}); err != nil {
			return err
		}
	} else if err != badgerdb.ErrKeyNotFound {
		return err
	}
	// Older databases have a latest edge but no history. Preserve that snapshot
	// before the first edit so earlier knowledge remains reconstructible.
	if count == 0 {
		if old, err := txn.Get(edgeKey(e.Namespace, e.ID)); err == nil {
			var previous core.Edge
			if err := old.Value(func(value []byte) error { return json.Unmarshal(value, &previous) }); err != nil {
				return err
			}
			data, err := json.Marshal(previous)
			if err != nil {
				return err
			}
			count++
			if err := txn.Set(edgeHistoryKey(e.Namespace, e.ID, count), data); err != nil {
				return err
			}
		} else if err != badgerdb.ErrKeyNotFound {
			return err
		}
	}
	data, err := json.Marshal(e)
	if err != nil {
		return err
	}
	count++
	if err := txn.Set(edgeHistoryKey(e.Namespace, e.ID, count), data); err != nil {
		return err
	}
	var encoded [8]byte
	binary.BigEndian.PutUint64(encoded[:], count)
	return txn.Set(edgeCountKey(e.Namespace, e.ID), encoded[:])
}

func edgeSrcKey(ns string, srcID, edgeID uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/%s", prefixEdgeSrc, ns, srcID, edgeID))
}

func edgeDstKey(ns string, dstID, edgeID uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/%s", prefixEdgeDst, ns, dstID, edgeID))
}

func edgeSrcPrefix(ns string, nodeID uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/", prefixEdgeSrc, ns, nodeID))
}

func edgeDstPrefix(ns string, nodeID uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/", prefixEdgeDst, ns, nodeID))
}

func sourceKey(ns, externalID string) []byte {
	return []byte(fmt.Sprintf("%s%s/%s", prefixSource, ns, externalID))
}

func fingerprintKey(ns, fingerprint string) []byte {
	return []byte(fmt.Sprintf("%s%s/%s", prefixFingerprint, ns, fingerprint))
}

func nodeLatestPrefix(ns string) []byte {
	return []byte(fmt.Sprintf("%s%s/", prefixNodeLatest, ns))
}

func (g *GraphStore) UpsertNode(_ context.Context, n core.Node) error {
	if n.ID == uuid.Nil {
		n.ID = uuid.New()
	}
	if n.TxTime.IsZero() {
		n.TxTime = time.Now()
	}
	if n.ValidFrom.IsZero() {
		n.ValidFrom = n.TxTime
	}

	return g.db.Update(func(txn *badgerdb.Txn) error {
		// determine version
		var version uint64 = 1
		latestKey := nodeLatestKey(n.Namespace, n.ID)
		item, err := txn.Get(latestKey)
		if err == nil {
			var existing core.Node
			if err := item.Value(func(val []byte) error {
				return json.Unmarshal(val, &existing)
			}); err == nil {
				version = existing.Version + 1
			}
		}
		n.Version = version

		data, err := json.Marshal(n)
		if err != nil {
			return fmt.Errorf("marshal node: %w", err)
		}

		// write versioned key
		if err := txn.Set(nodeKey(n.Namespace, n.ID, version), data); err != nil {
			return err
		}
		// write latest key
		if err := txn.Set(latestKey, data); err != nil {
			return err
		}
		if err := indexNodeLexicalTxn(txn, n); err != nil {
			return err
		}
		if n.Fingerprint != "" {
			return txn.Set(fingerprintKey(n.Namespace, n.Fingerprint), []byte(n.ID.String()))
		}
		return nil
	})
}

func (g *GraphStore) UpsertNodeIfVersion(_ context.Context, n core.Node, expectedVersion uint64) (bool, error) {
	if n.ID == uuid.Nil {
		return false, fmt.Errorf("conditional node update requires an ID")
	}
	if n.TxTime.IsZero() {
		n.TxTime = time.Now()
	}
	if n.ValidFrom.IsZero() {
		n.ValidFrom = n.TxTime
	}
	updated := false
	err := g.db.Update(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(nodeLatestKey(n.Namespace, n.ID))
		if err == badgerdb.ErrKeyNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		var latest core.Node
		if err := item.Value(func(value []byte) error { return json.Unmarshal(value, &latest) }); err != nil {
			return err
		}
		if latest.Version != expectedVersion {
			return nil
		}
		if !n.TxTime.After(latest.TxTime) {
			n.TxTime = latest.TxTime.Add(time.Microsecond)
		}
		n.Version = expectedVersion + 1
		data, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if err := txn.Set(nodeKey(n.Namespace, n.ID, n.Version), data); err != nil {
			return err
		}
		if err := txn.Set(nodeLatestKey(n.Namespace, n.ID), data); err != nil {
			return err
		}
		if err := indexNodeLexicalTxn(txn, n); err != nil {
			return err
		}
		if n.Fingerprint != "" {
			if err := txn.Set(fingerprintKey(n.Namespace, n.Fingerprint), []byte(n.ID.String())); err != nil {
				return err
			}
		}
		updated = true
		return nil
	})
	if err == badgerdb.ErrConflict {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return updated, nil
}

func (g *GraphStore) GetNode(_ context.Context, ns string, id uuid.UUID) (*core.Node, error) {
	var n core.Node
	err := g.db.View(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(nodeLatestKey(ns, id))
		if err == badgerdb.ErrKeyNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		return item.Value(func(val []byte) error {
			return json.Unmarshal(val, &n)
		})
	})
	if err != nil {
		return nil, err
	}
	if n.ID == uuid.Nil {
		return nil, nil
	}
	return &n, nil
}

func (g *GraphStore) GetNodeByFingerprint(_ context.Context, ns, fingerprint string) (*core.Node, error) {
	if fingerprint == "" {
		return nil, nil
	}
	var id uuid.UUID
	err := g.db.View(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(fingerprintKey(ns, fingerprint))
		if err == badgerdb.ErrKeyNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		return item.Value(func(val []byte) error {
			parsed, err := uuid.Parse(string(val))
			if err != nil {
				return err
			}
			id = parsed
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if id != uuid.Nil {
		n, err := g.GetNode(context.Background(), ns, id)
		if err != nil || n == nil {
			return n, err
		}
		if n.Fingerprint == fingerprint && n.IsValidAt(time.Now()) {
			return n, nil
		}
	}

	var found *core.Node
	err = g.db.View(func(txn *badgerdb.Txn) error {
		prefix := nodeLatestPrefix(ns)
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()
		now := time.Now()
		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &n)
			}); err != nil {
				return err
			}
			if n.Namespace != ns {
				continue
			}
			if n.Fingerprint == fingerprint && n.IsValidAt(now) {
				found = &n
				return nil
			}
		}
		return nil
	})
	return found, err
}

func (g *GraphStore) TouchNode(_ context.Context, ns string, id uuid.UUID, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	return g.db.Update(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(nodeLatestKey(ns, id))
		if err == badgerdb.ErrKeyNotFound {
			return fmt.Errorf("node %s not found in namespace %s", id, ns)
		}
		if err != nil {
			return err
		}
		var n core.Node
		if err := item.Value(func(val []byte) error { return json.Unmarshal(val, &n) }); err != nil {
			return err
		}
		if !at.After(n.TxTime) {
			at = n.TxTime.Add(time.Microsecond)
		}
		n.TxTime = at
		n.Version++
		data, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if err := txn.Set(nodeKey(ns, id, n.Version), data); err != nil {
			return err
		}
		return txn.Set(nodeLatestKey(ns, id), data)
	})
}

func (g *GraphStore) AsOf(_ context.Context, ns string, id uuid.UUID, t time.Time) (*core.Node, error) {
	var result *core.Node
	err := g.db.View(func(txn *badgerdb.Txn) error {
		prefix := nodePrefix(ns, id)
		opts := badgerdb.DefaultIteratorOptions
		opts.Reverse = true
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()
		for it.Seek(append(prefix, 0xFF)); it.ValidForPrefix(prefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error { return json.Unmarshal(val, &n) }); err != nil {
				return err
			}
			if n.IsValidAt(t) && !n.TxTime.After(t) {
				result = &n
				break
			}
		}
		return nil
	})
	return result, err
}

func (g *GraphStore) At(_ context.Context, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error) {
	var result *core.Node
	err := g.db.View(func(txn *badgerdb.Txn) error {
		prefix := nodePrefix(ns, id)
		opts := badgerdb.DefaultIteratorOptions
		opts.Reverse = true
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()

		// seek to end of prefix range
		seekKey := append(prefix, 0xFF)
		for it.Seek(seekKey); it.ValidForPrefix(prefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &n)
			}); err != nil {
				return err
			}
			if !n.TxTime.After(knownAt) {
				if n.IsValidAt(validAt) {
					result = &n
				}
				return nil
			}
		}
		return nil
	})
	return result, err
}

func (g *GraphStore) History(_ context.Context, ns string, id uuid.UUID) ([]core.Node, error) {
	var nodes []core.Node
	err := g.db.View(func(txn *badgerdb.Txn) error {
		prefix := nodePrefix(ns, id)
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &n)
			}); err != nil {
				return err
			}
			nodes = append(nodes, n)
		}
		return nil
	})
	return nodes, err
}

func jsonUnmarshalNode(val []byte, n *core.Node) error {
	return json.Unmarshal(val, n)
}

func (g *GraphStore) SearchText(_ context.Context, q store.TextQuery) ([]core.ScoredNode, error) {
	if err := g.ensureLexicalIndex(q.Namespace); err != nil {
		return nil, err
	}
	var nodes []core.Node
	err := g.db.View(func(txn *badgerdb.Txn) error {
		ids, indexed := lookupLexicalCandidatesTxn(txn, q)
		if !indexed {
			prefix := nodeLatestPrefix(q.Namespace)
			opts := badgerdb.DefaultIteratorOptions
			opts.Prefix = prefix
			opts.PrefetchValues = false
			it := txn.NewIterator(opts)
			defer it.Close()
			prefixStr := string(prefix)
			for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
				rest := strings.TrimPrefix(string(it.Item().Key()), prefixStr)
				if strings.Contains(rest, "/") {
					continue
				}
				if id, err := uuid.Parse(rest); err == nil {
					ids = append(ids, id)
				}
			}
		}
		for _, id := range ids {
			node, err := nodeAtTxn(txn, q.Namespace, id, q.ValidAt, q.KnownAt)
			if err != nil {
				return err
			}
			if node != nil && node.Namespace == q.Namespace {
				nodes = append(nodes, *node)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return store.RankTextCandidates(nodes, q), nil
}

func nodeAtTxn(txn *badgerdb.Txn, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error) {
	prefix := nodePrefix(ns, id)
	opts := badgerdb.DefaultIteratorOptions
	opts.Reverse = true
	opts.Prefix = prefix
	it := txn.NewIterator(opts)
	defer it.Close()
	for it.Seek(append(append([]byte(nil), prefix...), 0xFF)); it.ValidForPrefix(prefix); it.Next() {
		var n core.Node
		if err := it.Item().Value(func(val []byte) error { return json.Unmarshal(val, &n) }); err != nil {
			return nil, err
		}
		if !n.TxTime.After(knownAt) {
			if n.IsValidAt(validAt) {
				return &n, nil
			}
			return nil, nil
		}
	}
	return nil, nil
}

func (g *GraphStore) UpsertEdge(_ context.Context, e core.Edge) error {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.TxTime.IsZero() {
		e.TxTime = time.Now()
	}
	if e.ValidFrom.IsZero() {
		e.ValidFrom = e.TxTime
	}

	return g.updateEdgeWithRetry(func(txn *badgerdb.Txn) error {
		current := e
		if item, err := txn.Get(edgeKey(e.Namespace, e.ID)); err == nil {
			var previous core.Edge
			if err := item.Value(func(value []byte) error { return json.Unmarshal(value, &previous) }); err != nil {
				return err
			}
			if !current.TxTime.After(previous.TxTime) {
				current.TxTime = previous.TxTime.Add(time.Microsecond)
			}
		} else if err != badgerdb.ErrKeyNotFound {
			return err
		}
		data, err := json.Marshal(current)
		if err != nil {
			return fmt.Errorf("marshal edge: %w", err)
		}
		if err := appendEdgeVersion(txn, current); err != nil {
			return err
		}
		if err := txn.Set(edgeKey(e.Namespace, e.ID), data); err != nil {
			return err
		}
		if err := txn.Set(edgeSrcKey(e.Namespace, e.Src, e.ID), nil); err != nil {
			return err
		}
		return txn.Set(edgeDstKey(e.Namespace, e.Dst, e.ID), nil)
	})
}

func (g *GraphStore) InvalidateEdge(_ context.Context, ns string, id uuid.UUID, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	return g.updateEdgeWithRetry(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(edgeKey(ns, id))
		if err == badgerdb.ErrKeyNotFound {
			return fmt.Errorf("edge %s not found in namespace %s", id, ns)
		}
		if err != nil {
			return err
		}

		var e core.Edge
		if err := item.Value(func(val []byte) error {
			return json.Unmarshal(val, &e)
		}); err != nil {
			return err
		}

		previousTx := e.TxTime
		e.InvalidatedAt = &at
		e.TxTime = at
		if !e.TxTime.After(previousTx) {
			e.TxTime = previousTx.Add(time.Microsecond)
		}
		if err := appendEdgeVersion(txn, e); err != nil {
			return err
		}
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		return txn.Set(edgeKey(ns, id), data)
	})
}

func (g *GraphStore) updateEdgeWithRetry(fn func(*badgerdb.Txn) error) error {
	for attempt := 0; attempt < 16; attempt++ {
		err := g.db.Update(fn)
		if err != badgerdb.ErrConflict {
			return err
		}
	}
	return fmt.Errorf("edge changed repeatedly; retry operation")
}

func (g *GraphStore) GetEdges(_ context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return g.EdgesFrom(context.Background(), ns, nodeID, nil)
}

func (g *GraphStore) GetEdgesTo(_ context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return g.EdgesTo(context.Background(), ns, nodeID, nil)
}

func (g *GraphStore) EdgesFrom(_ context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return g.edgesByIndex(edgeSrcPrefix(ns, nodeID), ns, edgeTypes)
}

func (g *GraphStore) EdgesTo(_ context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return g.edgesByIndex(edgeDstPrefix(ns, nodeID), ns, edgeTypes)
}

func (g *GraphStore) edgesByIndex(prefix []byte, ns string, edgeTypes []string) ([]core.Edge, error) {
	return g.edgesByIndexAt(prefix, ns, edgeTypes, time.Now(), time.Now())
}

func (g *GraphStore) edgesByIndexAt(prefix []byte, ns string, edgeTypes []string, validAt, knownAt time.Time) ([]core.Edge, error) {
	typeSet := sliceToSet(edgeTypes)
	var edges []core.Edge

	err := g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		opts.PrefetchValues = false
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			// extract edge ID from index key (last 36 chars)
			key := it.Item().Key()
			keyStr := string(key)
			if len(keyStr) < 36 {
				continue
			}
			edgeIDStr := keyStr[len(keyStr)-36:]
			edgeID, err := uuid.Parse(edgeIDStr)
			if err != nil {
				continue
			}

			// fetch the actual edge
			eItem, err := txn.Get(edgeKey(ns, edgeID))
			if err != nil {
				continue
			}
			var e core.Edge
			if err := eItem.Value(func(val []byte) error {
				return json.Unmarshal(val, &e)
			}); err != nil {
				continue
			}
			if !knownAt.IsZero() {
				previous, err := edgeAt(txn, ns, edgeID, knownAt)
				if err != nil {
					return err
				}
				if previous == nil {
					continue
				}
				e = *previous
			}

			if !e.IsActiveAtKnown(validAt, knownAt) {
				continue
			}
			// Old index entries are retained for historical walks after an edge
			// changes endpoints. Check the selected version's endpoint before use.
			if bytes.HasPrefix(prefix, []byte(prefixEdgeSrc)) && !bytes.HasPrefix(edgeSrcKey(ns, e.Src, e.ID), prefix) {
				continue
			}
			if bytes.HasPrefix(prefix, []byte(prefixEdgeDst)) && !bytes.HasPrefix(edgeDstKey(ns, e.Dst, e.ID), prefix) {
				continue
			}
			if len(typeSet) > 0 && !typeSet[e.Type] {
				continue
			}
			edges = append(edges, e)
		}
		return nil
	})
	return edges, err
}

func edgeAt(txn *badgerdb.Txn, ns string, id uuid.UUID, knownAt time.Time) (*core.Edge, error) {
	prefix := edgeHistoryPrefix(ns, id)
	opts := badgerdb.DefaultIteratorOptions
	opts.Prefix = prefix
	opts.Reverse = true
	it := txn.NewIterator(opts)
	defer it.Close()
	for it.Seek(append(append([]byte(nil), prefix...), 0xff)); it.ValidForPrefix(prefix); it.Next() {
		var e core.Edge
		if err := it.Item().Value(func(value []byte) error { return json.Unmarshal(value, &e) }); err != nil {
			return nil, err
		}
		if !e.TxTime.After(knownAt) {
			return &e, nil
		}
	}
	// Compatibility with snapshots written before edge history was introduced.
	item, err := txn.Get(edgeKey(ns, id))
	if err == badgerdb.ErrKeyNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var e core.Edge
	if err := item.Value(func(value []byte) error { return json.Unmarshal(value, &e) }); err != nil {
		return nil, err
	}
	if e.TxTime.After(knownAt) {
		return nil, nil
	}
	return &e, nil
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

	visited := make(map[uuid.UUID]struct{})
	var result []core.Node
	queue := make([]uuid.UUID, len(q.SeedIDs))
	copy(queue, q.SeedIDs)

	for depth := 0; depth < maxDepth && len(queue) > 0; depth++ {
		var next []uuid.UUID
		for _, id := range queue {
			if _, seen := visited[id]; seen {
				continue
			}
			visited[id] = struct{}{}

			// resolve node
			n, err := g.At(ctx, q.Namespace, id, asOf, knownAt)
			if err != nil {
				return nil, err
			}
			if n != nil {
				result = append(result, *n)
			}

			// expand edges
			edges, err := g.edgesByIndexAt(edgeSrcPrefix(q.Namespace, id), q.Namespace, q.EdgeTypes, asOf, knownAt)
			if err != nil {
				return nil, err
			}
			for _, e := range edges {
				if q.MinWeight > 0 && e.Weight < q.MinWeight {
					continue
				}
				if _, seen := visited[e.Dst]; !seen {
					next = append(next, e.Dst)
				}
			}
		}
		queue = next
	}
	return result, nil
}

func (g *GraphStore) RetractNode(_ context.Context, ns string, id uuid.UUID, reason string, at time.Time) error {
	if at.IsZero() {
		at = time.Now()
	}
	return g.db.Update(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(nodeLatestKey(ns, id))
		if err == badgerdb.ErrKeyNotFound {
			return fmt.Errorf("node %s not found in namespace %s", id, ns)
		}
		if err != nil {
			return err
		}
		var n core.Node
		if err := item.Value(func(val []byte) error { return json.Unmarshal(val, &n) }); err != nil {
			return err
		}
		txAt := at
		if !txAt.After(n.TxTime) {
			txAt = n.TxTime.Add(time.Microsecond)
		}
		n.ValidUntil = &at
		n.TxTime = txAt
		n.Version++
		nodeData, err := json.Marshal(n)
		if err != nil {
			return err
		}
		if err := txn.Set(nodeKey(ns, id, n.Version), nodeData); err != nil {
			return err
		}
		if err := txn.Set(nodeLatestKey(ns, id), nodeData); err != nil {
			return err
		}
		edge := core.Edge{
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
		edgeData, err := json.Marshal(edge)
		if err != nil {
			return err
		}
		if err := appendEdgeVersion(txn, edge); err != nil {
			return err
		}
		if err := txn.Set(edgeKey(ns, edge.ID), edgeData); err != nil {
			return err
		}
		if err := txn.Set(edgeSrcKey(ns, edge.Src, edge.ID), nil); err != nil {
			return err
		}
		return txn.Set(edgeDstKey(ns, edge.Dst, edge.ID), nil)
	})
}

func (g *GraphStore) UpsertSource(_ context.Context, s core.Source) error {
	if s.ID == uuid.Nil {
		s.ID = uuid.New()
	}
	s.UpdatedAt = time.Now()

	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("marshal source: %w", err)
	}
	return g.db.Update(func(txn *badgerdb.Txn) error {
		return txn.Set(sourceKey(s.Namespace, s.ExternalID), data)
	})
}

func (g *GraphStore) GetSourceByExternalID(_ context.Context, ns, externalID string) (*core.Source, error) {
	var s core.Source
	err := g.db.View(func(txn *badgerdb.Txn) error {
		item, err := txn.Get(sourceKey(ns, externalID))
		if err == badgerdb.ErrKeyNotFound {
			return nil
		}
		if err != nil {
			return err
		}
		return item.Value(func(val []byte) error {
			return json.Unmarshal(val, &s)
		})
	})
	if err != nil {
		return nil, err
	}
	if s.ID == uuid.Nil {
		return nil, nil
	}
	return &s, nil
}

func (g *GraphStore) UpdateCredibility(_ context.Context, ns string, id uuid.UUID, delta float64) error {
	return g.db.Update(func(txn *badgerdb.Txn) error {
		// scan sources to find by UUID
		prefix := []byte(prefixSource + ns + "/")
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			var s core.Source
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &s)
			}); err != nil {
				continue
			}
			if s.ID == id && s.Namespace == ns {
				// Update Beta distribution: shift mean toward positive/negative
				// Positive delta increases Alpha, negative increases Beta
				if delta > 0 {
					s.Alpha += delta * 10
				} else {
					s.Beta += -delta * 10
				}
				// Ensure Alpha, Beta stay positive
				if s.Alpha < 1 {
					s.Alpha = 1
				}
				if s.Beta < 1 {
					s.Beta = 1
				}
				s.UpdatedAt = time.Now()
				data, err := json.Marshal(s)
				if err != nil {
					return err
				}
				return txn.Set(it.Item().KeyCopy(nil), data)
			}
		}
		return fmt.Errorf("source %s not found", id)
	})
}

func (g *GraphStore) Diff(_ context.Context, ns string, t1, t2 time.Time) ([]store.NodeDiff, error) {
	// Scan all versioned node keys under the namespace prefix and filter by TxTime.
	nsPrefix := []byte(fmt.Sprintf("%s%s/", prefixNode, ns))
	var diffs []store.NodeDiff

	err := g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = nsPrefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(nsPrefix); it.ValidForPrefix(nsPrefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &n)
			}); err != nil {
				return err
			}
			if n.Namespace != ns {
				continue
			}
			if n.TxTime.After(t1) && !n.TxTime.After(t2) {
				change := store.DiffAdded
				if n.Version > 1 {
					change = store.DiffModified
				}
				if n.ValidUntil != nil && !n.ValidUntil.After(t2) {
					change = store.DiffRemoved
				}
				diffs = append(diffs, store.NodeDiff{Node: n, Change: change})
			}
		}
		return nil
	})
	return diffs, err
}

func (g *GraphStore) ValidAt(_ context.Context, ns string, t time.Time, labels []string) ([]core.Node, error) {
	// Scan latest node keys for the namespace and filter by IsValidAt.
	nsPrefix := []byte(fmt.Sprintf("%s%s/", prefixNodeLatest, ns))
	var result []core.Node

	err := g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = nsPrefix
		it := txn.NewIterator(opts)
		defer it.Close()

		for it.Seek(nsPrefix); it.ValidForPrefix(nsPrefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error {
				return json.Unmarshal(val, &n)
			}); err != nil {
				return err
			}
			if n.Namespace != ns || !n.IsValidAt(t) {
				continue
			}
			if len(labels) > 0 && !badgerHasAllLabels(n, labels) {
				continue
			}
			result = append(result, n)
		}
		return nil
	})
	return result, err
}

func (g *GraphStore) AllNodes(_ context.Context, ns string) ([]core.Node, error) {
	nsPrefix := nodeLatestPrefix(ns)
	var result []core.Node
	err := g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = nsPrefix
		it := txn.NewIterator(opts)
		defer it.Close()
		for it.Seek(nsPrefix); it.ValidForPrefix(nsPrefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error { return json.Unmarshal(val, &n) }); err != nil {
				return err
			}
			if n.Namespace == ns {
				result = append(result, n)
			}
		}
		return nil
	})
	return result, err
}

func (g *GraphStore) AllEdges(_ context.Context, ns string) ([]core.Edge, error) {
	prefix := []byte(prefixEdge + ns + "/")
	var result []core.Edge
	err := g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()
		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			var e core.Edge
			if err := it.Item().Value(func(val []byte) error { return json.Unmarshal(val, &e) }); err != nil {
				return err
			}
			if e.Namespace == ns {
				result = append(result, e)
			}
		}
		return nil
	})
	return result, err
}

func (g *GraphStore) AllSources(_ context.Context, ns string) ([]core.Source, error) {
	prefix := []byte(prefixSource + ns + "/")
	var result []core.Source
	err := g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = prefix
		it := txn.NewIterator(opts)
		defer it.Close()
		for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
			var s core.Source
			if err := it.Item().Value(func(val []byte) error { return json.Unmarshal(val, &s) }); err != nil {
				return err
			}
			if s.Namespace == ns {
				result = append(result, s)
			}
		}
		return nil
	})
	return result, err
}

func badgerHasAllLabels(n core.Node, labels []string) bool {
	for _, l := range labels {
		if !n.HasLabel(l) {
			return false
		}
	}
	return true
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
