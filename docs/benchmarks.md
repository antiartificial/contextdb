---
title: Benchmarks
---

# Benchmarks

ContextDB ships deterministic, CI-verified benchmark suites plus a CLI evaluator for external JSONL datasets (`LongMemEval-S`, `LoCoMo`, and custom corpora).

## Running Benchmarks

```bash
# Standardized LongMemEval, LoCoMo, and Contradiction-Stress suite (JSON + Markdown output)
make bench
# or directly:
bash scripts/run-benchmarks.sh bench-summary.json bench-summary.md

# Sourced retrieval, conflict resolution, and token-budget quality evaluation
make bench-sourced

# Adversarial poisoning and bi-temporal consistency suite
make bench-adversarial

# External JSONL corpus evaluation (LongMemEval-S / LoCoMo / custom JSONL)
contextdb eval corpus --in ./testdata/sample_corpus.jsonl --top-k 5 --min-top1 0.80 --json-out eval.json --markdown-out eval.md

# Representative corpus ranking snapshot and historical diff
contextdb eval ranking --out ranking-eval.json --markdown-out ranking-eval.md
contextdb eval ranking --compare previous-ranking-eval.json --diff-markdown
```

## Standardized Public Benchmark Suite (`LongMemEval`, `LoCoMo`, `Contradiction-Stress`)

Reproduce the CI-verified evaluation suite (`bench/suite_v18_test.go`) comparing ContextDB epistemic retrieval against cosine-only vector RAG:

| Suite | Cases | Plain Cosine RAG Top-1 | ContextDB Top-1 | Delta | p50 (ms) | p95 (ms) |
|:------|------:|-----------------------:|----------------:|------:|---------:|---------:|
| LongMemEval (Temporal Supersession) | 12 | 0.0% | 100.0% | +100.0 pp | 0.029 | 0.087 |
| LoCoMo (Multi-Session + Virtual View) | 12 | 0.0% | 100.0% | +100.0 pp | 0.037 | 0.060 |
| Contradiction-Stress (Poisoning + Refutation) | 12 | 0.0% | 100.0% | +100.0 pp | 0.021 | 0.025 |

> Latency figures above were measured on embedded in-memory storage during deterministic CI evaluation (`go test -v -count=1 ./bench -run TestBenchmarkSuiteLongMemEvalLoCoMoContradiction`). Re-run on target hardware before comparing cross-host latency.

## External JSONL Corpus Evaluator (`contextdb eval corpus`)

Use `contextdb eval corpus` (`internal/evalcorpus`) to benchmark external `LongMemEval-S`, `LoCoMo`, or domain-specific JSONL datasets with live OpenAI/local embeddings or offline deterministic hashing:

- Reports **Top-1 accuracy**, **Recall@3**, **MRR**, and **p50/p95 retrieval latency**.
- Exports machine-readable JSON (`--json-out` / `--out`) and Markdown tables (`--markdown-out`).
- Enforces CI quality gates via `--min-top1`.

## Representative Corpus Ranking Snapshots (`contextdb eval ranking`)

`contextdb eval ranking` evaluates the representative corpus in `testdata/corpus.go` and emits top-k results, expected rank, reciprocal rank, MRR, and weighted score breakdowns (`similarity`, `confidence`, `recency`, `utility`). Pass `--compare previous.json --diff-markdown` before ranking changes to inspect MRR deltas, pass flips, and top-score movements.

## Sourced Retrieval & Adversarial Resistance

- **Sourced quality invariants (`bench/v1_sourced_eval_test.go`):** Verifies sourced exact identifiers, superseded claims, conflicting sources, late-arriving corrections, abstention on unrelated queries, and token-budgeted packing across BadgerDB and PostgreSQL.
- **Adversarial poisoning (`bench/adversarial/poisoning_test.go`):** Floods low-credibility writes and near-duplicate contradictions, verifying that Beta source credibility and admission gating prevent memory poisoning.
- **Temporal consistency (`bench/adversarial/temporal_test.go`):** Verifies bi-temporal `AsOf` and `KnownAt` query isolation across overlapping validity windows.
