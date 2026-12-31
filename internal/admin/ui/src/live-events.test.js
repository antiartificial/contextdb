import assert from 'node:assert/strict'
import test from 'node:test'
import { appendLiveEvent, buildAPIKeyCreatePayload } from './live-events.js'

test('appendLiveEvent deduplicates by id and caps buffer length', () => {
  let events = []
  events = appendLiveEvent(events, { id: 'e1', type: 'node_upserted' }, 2)
  events = appendLiveEvent(events, { id: 'e2', type: 'feedback' }, 2)
  events = appendLiveEvent(events, { id: 'e1', type: 'node_upserted' }, 2)
  assert.deepEqual(events.map((e) => e.id), ['e1', 'e2'])
  events = appendLiveEvent(events, { id: 'e3', type: 'branch_promoted' }, 2)
  assert.deepEqual(events.map((e) => e.id), ['e3', 'e1'])
})

test('buildAPIKeyCreatePayload normalizes permissions and positive ttl', () => {
  assert.deepEqual(
    buildAPIKeyCreatePayload({ tenant: ' acme ', name: ' ci ', read: true, write: true, ttlSeconds: '3600' }),
    { tenant: 'acme', name: 'ci', permissions: ['read', 'write'], ttl_seconds: 3600 },
  )
  assert.deepEqual(
    buildAPIKeyCreatePayload({ tenant: 'acme', name: 'ro', ttlSeconds: '0' }),
    { tenant: 'acme', name: 'ro', permissions: ['read'] },
  )
})
