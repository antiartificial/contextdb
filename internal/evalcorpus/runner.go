// Package evalcorpus evaluates ContextDB against external JSONL benchmark datasets
// (LongMemEval-S, LoCoMo, or custom epistemic corpora) with pluggable or deterministic embedders.
package evalcorpus

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/internal/embedding"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

// MemoryRecord is one claim or session turn inside a JSONL evaluation case.
type MemoryRecord struct {
	Content    string     `json:"content"`
	SourceID   string     `json:"source_id,omitempty"`
	Labels     []string   `json:"labels,omitempty"`
	Confidence float64    `json:"confidence,omitempty"`
	ValidFrom  *time.Time `json:"valid_from,omitempty"`
	ValidUntil *time.Time `json:"valid_until,omitempty"`
	IsTarget   bool       `json:"is_target,omitempty"`
	Refuted    bool       `json:"refuted,omitempty"`
	Validated  bool       `json:"validated,omitempty"`
}

// DatasetCase is one evaluation scenario read from a LongMemEval/LoCoMo JSONL file.
type DatasetCase struct {
	ID             string         `json:"id"`
	Suite          string         `json:"suite"`
	Query          string         `json:"query"`
	ExpectedAnswer string         `json:"expected_answer,omitempty"`
	AsOf           *time.Time     `json:"as_of,omitempty"`
	TopK           int            `json:"top_k,omitempty"`
	Memories       []MemoryRecord `json:"memories"`
}

// SuiteSummary aggregates metrics for one benchmark suite.
type SuiteSummary struct {
	Suite        string  `json:"suite"`
	Cases        int     `json:"cases"`
	Top1Accuracy float64 `json:"top1_accuracy"`
	RecallAt3    float64 `json:"recall_at_3"`
	MRR          float64 `json:"mrr"`
	P50LatencyMs float64 `json:"p50_latency_ms"`
	P95LatencyMs float64 `json:"p95_latency_ms"`
}

// CorpusEvalReport captures aggregate and per-suite evaluation metrics.
type CorpusEvalReport struct {
	GeneratedAt  time.Time      `json:"generated_at"`
	TotalCases   int            `json:"total_cases"`
	Top1Accuracy float64        `json:"top1_accuracy"`
	RecallAt3    float64        `json:"recall_at_3"`
	MRR          float64        `json:"mrr"`
	Suites       []SuiteSummary `json:"suites"`
}

// LoadJSONL reads newline-delimited DatasetCase records from r.
func LoadJSONL(r io.Reader) ([]DatasetCase, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	var cases []DatasetCase
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var c DatasetCase
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, fmt.Errorf("jsonl line %d: %w", lineNo, err)
		}
		if c.Suite == "" {
			c.Suite = "default"
		}
		cases = append(cases, c)
	}
	return cases, scanner.Err()
}

// Evaluate runs every DatasetCase against an isolated embedded ContextDB instance.
// If embedder is nil, a deterministic 64-dim bag-of-words hash embedder is used.
func Evaluate(ctx context.Context, cases []DatasetCase, embedder embedding.Embedder) (*CorpusEvalReport, error) {
	if len(cases) == 0 {
		return nil, fmt.Errorf("evalcorpus: at least one case is required")
	}
	if embedder == nil {
		embedder = hashEmbedder{dims: 64}
	}

	type suiteAcc struct {
		cases  int
		top1   int
		rec3   int
		mrrSum float64
		durs   []time.Duration
	}
	bySuite := make(map[string]*suiteAcc)
	totalTop1, totalRec3 := 0, 0
	totalMRR := 0.0

	for _, tc := range cases {
		db, err := client.Open(client.Options{
			Mode:             client.ModeEmbedded,
			VectorDimensions: embedder.Dimensions(),
			Embedder:         embedder,
		})
		if err != nil {
			return nil, err
		}
		ns := db.Namespace("eval", namespace.ModeBeliefSystem)
		targetIDs := make(map[string]bool)
		for _, mem := range tc.Memories {
			src := mem.SourceID
			if src == "" {
				src = "corpus"
			}
			conf := mem.Confidence
			if conf <= 0 {
				conf = 0.8
			}
			vf := time.Now().UTC().Add(-time.Hour)
			if mem.ValidFrom != nil {
				vf = *mem.ValidFrom
			}
			wr, err := ns.Write(ctx, client.WriteRequest{
				Content:    mem.Content,
				SourceID:   src,
				Labels:     mem.Labels,
				Confidence: conf,
				ValidFrom:  vf,
				ValidUntil: mem.ValidUntil,
				SkipDedup:  true,
			})
			if err != nil {
				_ = db.Close()
				return nil, fmt.Errorf("case %s write: %w", tc.ID, err)
			}
			if mem.IsTarget {
				targetIDs[wr.NodeID.String()] = true
			}
			if mem.Refuted {
				_, _ = ns.RefuteClaim(ctx, wr.NodeID, "refuted in dataset")
			}
			if mem.Validated {
				_, _ = ns.ValidateClaim(ctx, wr.NodeID)
			}
		}

		topK := tc.TopK
		if topK < 3 {
			topK = 5
		}
		req := client.RetrieveRequest{Text: tc.Query, TopK: topK}
		if tc.AsOf != nil {
			req.AsOf = *tc.AsOf
			req.ValidAt = *tc.AsOf
		}
		start := time.Now()
		res, err := ns.Retrieve(ctx, req)
		elapsed := time.Since(start)
		_ = db.Close()
		if err != nil {
			return nil, fmt.Errorf("case %s retrieve: %w", tc.ID, err)
		}

		rank := 0
		for i, item := range res {
			if targetIDs[item.Node.ID.String()] ||
				(tc.ExpectedAnswer != "" && strings.Contains(strings.ToLower(item.Node.Properties["text"].(string)), strings.ToLower(tc.ExpectedAnswer))) {
				rank = i + 1
				break
			}
		}

		acc := bySuite[tc.Suite]
		if acc == nil {
			acc = &suiteAcc{}
			bySuite[tc.Suite] = acc
		}
		acc.cases++
		acc.durs = append(acc.durs, elapsed)
		if rank == 1 {
			acc.top1++
			totalTop1++
		}
		if rank > 0 && rank <= 3 {
			acc.rec3++
			totalRec3++
		}
		if rank > 0 {
			rr := 1.0 / float64(rank)
			acc.mrrSum += rr
			totalMRR += rr
		}
	}

	suiteNames := make([]string, 0, len(bySuite))
	for name := range bySuite {
		suiteNames = append(suiteNames, name)
	}
	sort.Strings(suiteNames)

	summaries := make([]SuiteSummary, 0, len(suiteNames))
	for _, name := range suiteNames {
		acc := bySuite[name]
		summaries = append(summaries, SuiteSummary{
			Suite:        name,
			Cases:        acc.cases,
			Top1Accuracy: float64(acc.top1) / float64(acc.cases),
			RecallAt3:    float64(acc.rec3) / float64(acc.cases),
			MRR:          acc.mrrSum / float64(acc.cases),
			P50LatencyMs: pctMs(acc.durs, 0.50),
			P95LatencyMs: pctMs(acc.durs, 0.95),
		})
	}

	n := float64(len(cases))
	return &CorpusEvalReport{
		GeneratedAt:  time.Now().UTC(),
		TotalCases:   len(cases),
		Top1Accuracy: float64(totalTop1) / n,
		RecallAt3:    float64(totalRec3) / n,
		MRR:          totalMRR / n,
		Suites:       summaries,
	}, nil
}

// RenderMarkdown formats the corpus evaluation report as a Markdown table.
func (r *CorpusEvalReport) RenderMarkdown() string {
	var b strings.Builder
	b.WriteString("| Suite | Cases | Top-1 | Recall@3 | MRR | p50 (ms) | p95 (ms) |\n")
	b.WriteString("|:------|------:|------:|---------:|----:|---------:|---------:|\n")
	for _, s := range r.Suites {
		b.WriteString(fmt.Sprintf("| %s | %d | %.1f%% | %.1f%% | %.3f | %.3f | %.3f |\n",
			s.Suite, s.Cases, s.Top1Accuracy*100, s.RecallAt3*100, s.MRR, s.P50LatencyMs, s.P95LatencyMs))
	}
	return b.String()
}

type hashEmbedder struct{ dims int }

func (h hashEmbedder) embedOne(text string) []float32 {
	vec := make([]float32, h.dims)
	for _, tok := range strings.Fields(strings.ToLower(text)) {
		clean := strings.Trim(tok, ".,!?;:\"'()[]{}")
		if len(clean) < 2 {
			continue
		}
		f := fnv.New32a()
		_, _ = f.Write([]byte(clean))
		vec[int(f.Sum32())%h.dims] += 1
	}
	var sum float64
	for _, v := range vec {
		sum += float64(v * v)
	}
	if sum > 0 {
		inv := float32(1.0 / math.Sqrt(sum))
		for i := range vec {
			vec[i] *= inv
		}
	}
	return vec
}

func (h hashEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, t := range texts {
		out[i] = h.embedOne(t)
	}
	return out, nil
}

func (h hashEmbedder) Dimensions() int { return h.dims }

func pctMs(durs []time.Duration, p float64) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	return float64(cp[int(float64(len(cp)-1)*p)].Microseconds()) / 1000.0
}
