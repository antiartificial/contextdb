import assert from 'node:assert/strict'
import test from 'node:test'
import { buildDSLWorkbenchRequest, scoreBreakdownSegments } from './dsl-workbench.js'

test('buildDSLWorkbenchRequest parses token budget and counterfactual exclude sources', () => {
  const req = buildDSLWorkbenchRequest({
    namespace: ' ops ',
    query: 'search "TLS" | top 5',
    maxTokens: '450',
    excludeSources: 'bot-a, bot-b , ',
  })
  assert.deepEqual(req, {
    namespace: 'ops',
    query: 'search "TLS" | top 5',
    max_tokens: 450,
    exclude_sources: ['bot-a', 'bot-b'],
  })
})

test('scoreBreakdownSegments normalizes percentages across factors', () => {
  const segs = scoreBreakdownSegments({ similarity: 0.4, confidence: 0.3, recency: 0.2, utility: 0.1 })
  assert.equal(segs.length, 4)
  assert.equal(segs[0].pct, 40)
  assert.equal(segs[1].pct, 30)
  assert.equal(segs[2].pct, 20)
  assert.equal(segs[3].pct, 10)
})
