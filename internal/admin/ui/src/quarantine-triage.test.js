import assert from 'node:assert/strict'
import test from 'node:test'
import { buildReviewQueueQuery, summarizeQuarantinePlan } from './quarantine-triage.js'

test('buildReviewQueueQuery includes status, owner, and source_id filters', () => {
  const url = buildReviewQueueQuery({ namespace: 'ops', status: 'open', owner: 'alice', sourceId: 'bot-1' })
  assert.equal(url, '/admin/api/review/queue?ns=ops&status=open&owner=alice&source_id=bot-1')
})

test('summarizeQuarantinePlan counts dry-run and applied candidates', () => {
  const summary = summarizeQuarantinePlan({
    dry_run: true,
    candidates: [
      { source_id: 's1', applied: false },
      { source_id: 's2', applied: true },
    ],
  })
  assert.deepEqual(summary, { totalCandidates: 2, quarantinedCount: 1, dryRun: true })
})
