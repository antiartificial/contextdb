package badger

import (
	"fmt"
	"strings"

	badgerdb "github.com/dgraph-io/badger/v4"
	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

const (
	prefixLexTrigram = "lex/"
	prefixLexReady   = "lex-ready/"
)

func lexTrigramPrefix(ns, tri string) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/", prefixLexTrigram, ns, tri))
}

func lexTrigramKey(ns, tri string, id uuid.UUID) []byte {
	return []byte(fmt.Sprintf("%s%s/%s/%s", prefixLexTrigram, ns, tri, id))
}

func lexReadyKey(ns string) []byte {
	return []byte(prefixLexReady + ns)
}

// extractTrigrams returns unique 3-rune substrings across every lexical term
// in s. Because store.RankTextCandidates checks strings.Contains(body, term)
// for each lexical term, indexing all 3-rune trigrams of every body term
// guarantees an exact candidate superset for any query term of >= 3 runes.
func extractTrigrams(s string) []string {
	terms := store.LexicalTerms(s)
	if len(terms) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(terms)*4)
	out := make([]string, 0, len(terms)*4)
	for _, term := range terms {
		runes := []rune(term)
		if len(runes) < 3 {
			continue
		}
		for i := 0; i <= len(runes)-3; i++ {
			tri := string(runes[i : i+3])
			if _, ok := seen[tri]; !ok {
				seen[tri] = struct{}{}
				out = append(out, tri)
			}
		}
	}
	return out
}

func termTrigrams(term string) []string {
	runes := []rune(term)
	if len(runes) < 3 {
		return nil
	}
	seen := make(map[string]struct{}, len(runes))
	out := make([]string, 0, len(runes))
	for i := 0; i <= len(runes)-3; i++ {
		tri := string(runes[i : i+3])
		if _, ok := seen[tri]; !ok {
			seen[tri] = struct{}{}
			out = append(out, tri)
		}
	}
	return out
}

// indexNodeLexicalTxn adds trigram posting entries for n. Posting entries are
// additive across node versions so historical KnownAt queries never miss a
// node whose earlier version contained a term; nodeAtTxn + RankTextCandidates
// remain authoritative for temporal validity and exact scoring.
func indexNodeLexicalTxn(txn *badgerdb.Txn, n core.Node) error {
	text := core.NodeText(n)
	if text == "" {
		return nil
	}
	for _, tri := range extractTrigrams(text) {
		if err := txn.Set(lexTrigramKey(n.Namespace, tri, n.ID), nil); err != nil {
			return err
		}
	}
	return nil
}

// ensureLexicalIndex backfills the inverted trigram index once for namespaces
// created before v1.1.0, then sets a durable ready marker.
func (g *GraphStore) ensureLexicalIndex(ns string) error {
	ready := false
	err := g.db.View(func(txn *badgerdb.Txn) error {
		_, err := txn.Get(lexReadyKey(ns))
		if err == nil {
			ready = true
			return nil
		}
		if err == badgerdb.ErrKeyNotFound {
			return nil
		}
		return err
	})
	if err != nil || ready {
		return err
	}

	// Collect all versioned node texts in ns so historical versions are indexed.
	type docTokens struct {
		id       uuid.UUID
		trigrams []string
	}
	var docs []docTokens
	nsPrefix := []byte(fmt.Sprintf("%s%s/", prefixNode, ns))
	err = g.db.View(func(txn *badgerdb.Txn) error {
		opts := badgerdb.DefaultIteratorOptions
		opts.Prefix = nsPrefix
		it := txn.NewIterator(opts)
		defer it.Close()
		for it.Seek(nsPrefix); it.ValidForPrefix(nsPrefix); it.Next() {
			var n core.Node
			if err := it.Item().Value(func(val []byte) error {
				return jsonUnmarshalNode(val, &n)
			}); err != nil {
				return err
			}
			if n.Namespace != ns {
				continue
			}
			if tris := extractTrigrams(core.NodeText(n)); len(tris) > 0 {
				docs = append(docs, docTokens{id: n.ID, trigrams: tris})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}

	wb := g.db.NewWriteBatch()
	defer wb.Cancel()
	for _, doc := range docs {
		for _, tri := range doc.trigrams {
			if err := wb.Set(lexTrigramKey(ns, tri, doc.id), nil); err != nil {
				return err
			}
		}
	}
	if err := wb.Set(lexReadyKey(ns), []byte("1")); err != nil {
		return err
	}
	return wb.Flush()
}

// lookupLexicalCandidates uses the inverted trigram index to return a superset
// of candidate node IDs for q. Returns (ids, true) when the index was used, or
// (nil, false) when the query requires a fallback scan (e.g. only 1-2 char terms).
func lookupLexicalCandidatesTxn(txn *badgerdb.Txn, q store.TextQuery) ([]uuid.UUID, bool) {
	terms := store.LexicalTerms(q.Text)
	if len(terms) == 0 {
		return nil, true
	}

	// If the query has any identifier of >= 3 runes, RankTextCandidates requires
	// ALL identifiers to match, so intersecting their trigram posting lists is a
	// guaranteed superset even if other query words are < 3 runes.
	var reqIDs []string
	for _, id := range store.QueryIdentifiers(q.Text) {
		if len([]rune(id)) >= 3 {
			reqIDs = append(reqIDs, id)
		}
	}
	if len(reqIDs) > 0 {
		var intersected map[uuid.UUID]struct{}
		for _, idTerm := range reqIDs {
			matches := matchTermTrigramsTxn(txn, q.Namespace, idTerm)
			if len(matches) == 0 {
				return nil, true
			}
			if intersected == nil {
				intersected = matches
			} else {
				for nid := range intersected {
					if _, ok := matches[nid]; !ok {
						delete(intersected, nid)
					}
				}
				if len(intersected) == 0 {
					return nil, true
				}
			}
		}
		out := make([]uuid.UUID, 0, len(intersected))
		for nid := range intersected {
			out = append(out, nid)
		}
		return out, true
	}

	// Otherwise every term must have >= 3 runes to guarantee an exact superset
	// under OR matching across query terms.
	for _, term := range terms {
		if len([]rune(term)) < 3 {
			return nil, false
		}
	}

	union := make(map[uuid.UUID]struct{})
	for _, term := range terms {
		for nid := range matchTermTrigramsTxn(txn, q.Namespace, term) {
			union[nid] = struct{}{}
		}
	}
	out := make([]uuid.UUID, 0, len(union))
	for nid := range union {
		out = append(out, nid)
	}
	return out, true
}

func matchTermTrigramsTxn(txn *badgerdb.Txn, ns, term string) map[uuid.UUID]struct{} {
	tris := termTrigrams(term)
	if len(tris) == 0 {
		return nil
	}
	var cur map[uuid.UUID]struct{}
	for _, tri := range tris {
		posting := scanTrigramPostingTxn(txn, ns, tri)
		if len(posting) == 0 {
			return nil
		}
		if cur == nil {
			cur = posting
			continue
		}
		for nid := range cur {
			if _, ok := posting[nid]; !ok {
				delete(cur, nid)
			}
		}
		if len(cur) == 0 {
			return nil
		}
	}
	return cur
}

func scanTrigramPostingTxn(txn *badgerdb.Txn, ns, tri string) map[uuid.UUID]struct{} {
	prefix := lexTrigramPrefix(ns, tri)
	prefixStr := string(prefix)
	opts := badgerdb.DefaultIteratorOptions
	opts.Prefix = prefix
	opts.PrefetchValues = false
	it := txn.NewIterator(opts)
	defer it.Close()

	out := make(map[uuid.UUID]struct{})
	for it.Seek(prefix); it.ValidForPrefix(prefix); it.Next() {
		rest := strings.TrimPrefix(string(it.Item().Key()), prefixStr)
		if strings.Contains(rest, "/") {
			continue
		}
		if id, err := uuid.Parse(rest); err == nil {
			out[id] = struct{}{}
		}
	}
	return out
}
