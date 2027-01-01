package evalcorpus

import (
	"context"
	"strings"
	"testing"
)

func TestLoadJSONLAndEvaluateLongMemEvalAndLoCoMo(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"id":"lme-1","suite":"LongMemEval-S","query":"Where does Maya live now?","as_of":"2026-06-01T00:00:00Z","memories":[{"content":"Maya lived in Austin in 2024","source_id":"s1","valid_from":"2024-01-01T00:00:00Z","valid_until":"2025-01-01T00:00:00Z"},{"content":"Maya relocated to Seattle in 2025","source_id":"s2","valid_from":"2025-01-01T00:00:00Z","is_target":true}]}`,
		`{"id":"loc-1","suite":"LoCoMo","query":"What feature flag controls canary rollout?","memories":[{"content":"Unrelated lunch order notes","source_id":"chat","confidence":0.4},{"content":"Canary rollout uses feature flag ENABLE_CANARY_V2","source_id":"runbook","confidence":0.95,"validated":true,"is_target":true}]}`,
	}, "\n")

	cases, err := LoadJSONL(strings.NewReader(jsonl))
	if err != nil {
		t.Fatalf("load jsonl: %v", err)
	}
	if len(cases) != 2 {
		t.Fatalf("expected 2 cases, got %d", len(cases))
	}
	rep, err := Evaluate(context.Background(), cases, nil)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if rep.Top1Accuracy < 0.99 || rep.MRR < 0.99 || len(rep.Suites) != 2 {
		t.Fatalf("expected 100%% top-1 across both suites, got %+v", rep)
	}
	md := rep.RenderMarkdown()
	if !strings.Contains(md, "LongMemEval-S") || !strings.Contains(md, "LoCoMo") {
		t.Fatalf("missing suites in markdown:\n%s", md)
	}
}
