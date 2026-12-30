/**
 * Pure request builder and score breakdown helpers for Admin UI v2 DSL Workbench.
 */

export function buildDSLWorkbenchRequest({ namespace, query, maxTokens, excludeSources }) {
  const body = {
    namespace: (namespace || 'default').trim() || 'default',
    query: (query || '').trim(),
  }
  const parsedTokens = Number(maxTokens)
  if (Number.isFinite(parsedTokens) && parsedTokens > 0) {
    body.max_tokens = Math.floor(parsedTokens)
  }
  const excluded = String(excludeSources || '')
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
  if (excluded.length > 0) {
    body.exclude_sources = excluded
  }
  return body
}

export function scoreBreakdownSegments(breakdown = {}) {
  const sim = Math.max(0, Number(breakdown.similarity || 0))
  const conf = Math.max(0, Number(breakdown.confidence || 0))
  const rec = Math.max(0, Number(breakdown.recency || 0))
  const util = Math.max(0, Number(breakdown.utility || 0))
  const total = sim + conf + rec + util
  if (total <= 0) {
    return [
      { key: 'similarity', value: 0, pct: 0 },
      { key: 'confidence', value: 0, pct: 0 },
      { key: 'recency', value: 0, pct: 0 },
      { key: 'utility', value: 0, pct: 0 },
    ]
  }
  return [
    { key: 'similarity', value: sim, pct: Math.round((sim / total) * 100) },
    { key: 'confidence', value: conf, pct: Math.round((conf / total) * 100) },
    { key: 'recency', value: rec, pct: Math.round((rec / total) * 100) },
    { key: 'utility', value: util, pct: Math.round((util / total) * 100) },
  ]
}
