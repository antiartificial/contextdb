package store

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"github.com/antiartificial/contextdb/internal/core"
)

// RankTextCandidates ranks lexical candidates with BM25 TF-IDF scoring while
// preserving exact-phrase and literal-identifier dominance across all storage engines.
func RankTextCandidates(nodes []core.Node, q TextQuery) []core.ScoredNode {
	terms := lexicalTerms(q.Text)
	if len(terms) == 0 {
		return nil
	}
	identifiers := QueryIdentifiers(q.Text)
	phrases := QuotedPhrases(q.Text)
	phrase := strings.ToLower(strings.TrimSpace(q.Text))

	type candidateDoc struct {
		node        core.Node
		body        string
		tokens      []string
		tf          map[string]int
		exactBoost  bool
	}
	var docs []candidateDoc
	df := make(map[string]int, len(terms))
	totalLen := 0

	for _, n := range nodes {
		if n.Namespace != q.Namespace || !n.IsValidAt(q.ValidAt) {
			continue
		}
		matches := true
		for _, label := range q.Labels {
			if !n.HasLabel(label) {
				matches = false
				break
			}
		}
		if !matches {
			continue
		}
		body := strings.ToLower(core.NodeText(n))
		if body == "" || !MatchesIdentifiers(body, identifiers) {
			continue
		}
		phraseMatch := true
		for _, quoted := range phrases {
			if !strings.Contains(body, quoted) {
				phraseMatch = false
				break
			}
		}
		if !phraseMatch {
			continue
		}

		toks := lexicalTerms(body)
		tf := make(map[string]int, len(toks))
		for _, tok := range toks {
			tf[tok]++
		}
		found := 0
		for _, term := range terms {
			if tf[term] > 0 || strings.Contains(body, term) {
				found++
				df[term]++
			}
		}
		if found == 0 {
			continue
		}
		exact := strings.Contains(body, phrase)
		if !exact {
			for _, id := range identifiers {
				if strings.Contains(body, id) {
					exact = true
					break
				}
			}
		}
		totalLen += len(toks)
		docs = append(docs, candidateDoc{node: n, body: body, tokens: toks, tf: tf, exactBoost: exact})
	}
	if len(docs) == 0 {
		return nil
	}

	const (
		bm25K1 = 1.5
		bm25B  = 0.75
	)
	nDocs := float64(len(docs))
	avgDL := float64(totalLen) / nDocs
	if avgDL < 1 {
		avgDL = 1
	}

	rawScores := make([]float64, len(docs))
	maxRaw := 0.0
	for i, d := range docs {
		dl := float64(len(d.tokens))
		if dl < 1 {
			dl = 1
		}
		score := 0.0
		for _, term := range terms {
			freq := float64(d.tf[term])
			if freq == 0 && strings.Contains(d.body, term) {
				freq = 0.5 // substring fallback match
			}
			if freq <= 0 {
				continue
			}
			docFreq := float64(df[term])
			idf := math.Log(1.0 + (nDocs-docFreq+0.5)/(docFreq+0.5))
			denom := freq + bm25K1*(1.0-bm25B+bm25B*(dl/avgDL))
			score += idf * (freq * (bm25K1 + 1.0)) / denom
		}
		rawScores[i] = score
		if score > maxRaw {
			maxRaw = score
		}
	}

	out := make([]core.ScoredNode, 0, len(docs))
	for i, d := range docs {
		norm := 0.0
		if maxRaw > 0 {
			norm = (rawScores[i] / maxRaw) * 0.90
		}
		if d.exactBoost {
			norm = 1.0
		}
		out = append(out, core.ScoredNode{
			Node:            d.node,
			Score:           norm,
			SimilarityScore: norm,
			RetrievalSource: "lexical",
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			return out[i].Node.ID.String() < out[j].Node.ID.String()
		}
		return out[i].Score > out[j].Score
	})
	if q.TopK > 0 && len(out) > q.TopK {
		out = out[:q.TopK]
	}
	return out
}

func lexicalTerms(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.')
	})
}

// LexicalTerms exposes the ranker's tokenization to storage candidate indexes.
// Candidate indexes must return a superset; RankTextCandidates remains the
// authority for matching and ordering.
func LexicalTerms(s string) []string { return lexicalTerms(s) }

// QueryIdentifiers returns mixed letter/digit tokens that callers generally
// expect to match literally (invoice numbers, VIN fragments, ticket IDs).
func QueryIdentifiers(s string) []string {
	var ids []string
	for _, term := range lexicalTerms(s) {
		letter, digit := false, false
		for _, r := range term {
			letter = letter || unicode.IsLetter(r)
			digit = digit || unicode.IsDigit(r)
		}
		if letter && digit {
			ids = append(ids, term)
		}
	}
	return ids
}

func MatchesIdentifiers(text string, identifiers []string) bool {
	if len(identifiers) == 0 {
		return true
	}
	tokens := make(map[string]bool)
	for _, term := range lexicalTerms(text) {
		tokens[term] = true
	}
	for _, id := range identifiers {
		if !tokens[id] {
			return false
		}
	}
	return true
}

func QuotedPhrases(text string) []string {
	var phrases []string
	for {
		start := strings.IndexByte(text, '"')
		if start < 0 {
			break
		}
		text = text[start+1:]
		end := strings.IndexByte(text, '"')
		if end < 0 {
			break
		}
		if phrase := strings.ToLower(strings.TrimSpace(text[:end])); phrase != "" {
			phrases = append(phrases, phrase)
		}
		text = text[end+1:]
	}
	return phrases
}
