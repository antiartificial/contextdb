#!/usr/bin/env bash
set -euo pipefail

JSON_OUT="${1:-bench-summary.json}"
MD_OUT="${2:-bench-summary.md}"

CONTEXTDB_BENCH_JSON_OUT="${JSON_OUT}" \
CONTEXTDB_BENCH_MD_OUT="${MD_OUT}" \
go test -v -count=1 ./bench -run TestBenchmarkSuiteLongMemEvalLoCoMoContradiction

echo "--- Markdown Summary (${MD_OUT}) ---"
cat "${MD_OUT}"
