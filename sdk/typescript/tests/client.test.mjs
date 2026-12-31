import assert from 'node:assert/strict'
import { afterEach, test } from 'node:test'

const { ContextDB } = await import('../dist/index.js')
const requests = []
const originalFetch = globalThis.fetch

afterEach(() => {
  requests.length = 0
  globalThis.fetch = originalFetch
})

function mockFetch(handler) {
  globalThis.fetch = async (url, init = {}) => {
    const request = { url: String(url), method: init.method ?? 'GET', headers: new Headers(init.headers), body: init.body ? JSON.parse(init.body) : undefined }
    requests.push(request)
    return handler(request)
  }
}

function json(body, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

test('retrieve sends independent candidate and rerank budgets', async () => {
  mockFetch(() => json({ results: [] }))
  await new ContextDB('https://api.example').namespace('ns').retrieve({ text: 'INV-8Q7A', topK: 3, candidateK: 40, rerankK: 12 })
  assert.equal(requests[0].body.top_k, 3)
  assert.equal(requests[0].body.candidate_k, 40)
  assert.equal(requests[0].body.rerank_k, 12)
})

test('retrieveBudgeted returns token accounting and scoreBreakdown', async () => {
  mockFetch(() => json({
    results: [{ id: 'n1', namespace: 'team/a', labels: ['Claim'], properties: { text: 'hello' }, score: 0.9, similarity_score: 0.8, confidence_score: 0.9, recency_score: 1, utility_score: 0.5, score_breakdown: { similarity: 0.4, confidence: 0.3, recency: 0.1, utility: 0.1 }, retrieval_source: 'vector' }],
    token_budget: 25,
    tokens_used: 12,
    counting_method: 'char4_heuristic',
    omitted_count: 1,
    truncated: true,
  }))
  const res = await new ContextDB('https://api.example').namespace('team/a').retrieveBudgeted({ text: 'hello', maxTokens: 25 })
  assert.match(requests[0].url, /namespaces\/team%2Fa\/retrieve$/)
  assert.equal(requests[0].body.max_tokens, 25)
  assert.equal(res.tokenBudget, 25)
  assert.equal(res.tokensUsed, 12)
  assert.equal(res.omittedCount, 1)
  assert.equal(res.truncated, true)
  assert.equal(res.results[0].scoreBreakdown.confidence, 0.3)
})

test('source retraction sends a scoped correction', async () => {
  mockFetch(() => new Response(null, { status: 204 }))
  await new ContextDB('https://api.example').namespace('team/a').retractSourceAssertion('node-1', 'ledger/a', 'corrected')
  assert.match(requests[0].url, /namespaces\/team%2Fa\/nodes\/node-1\/retract-source$/)
  assert.deepEqual(requests[0].body, { source_id: 'ledger/a', reason: 'corrected' })
})

test('write, feedback, DSL, diff, and GDPR methods encode namespaces', async () => {
  mockFetch((req) => {
    if (req.url.endsWith('/write')) return json({ node_id: 'n1', admitted: true })
    if (req.url.endsWith('/validate')) return json({ node_id: 'n1', action: 'validate', confidence: 0.95, utility: 0.5 })
    if (req.url.endsWith('/query')) return json({ results: [] })
    if (req.url.includes('/belief-diff')) return json({ conflicts: [] })
    if (req.url.endsWith('/gdpr/erase')) return json({ nodes_erased: 1 })
    return json({ status: 'ok' })
  })
  const ns = new ContextDB('https://api.example').namespace('team/a b')
  await ns.write({ content: 'fact', sourceId: 'src', validFrom: '2026-01-01T00:00:00Z', memType: 'semantic', skipDedup: true })
  const fb = await ns.validateClaim('n1')
  await ns.queryDSL('search "fact" | top 5')
  await ns.beliefDiff(['n1'])
  await ns.gdprErase({ sourceId: 'src', reason: 'user request' })
  assert.match(requests[0].url, /namespaces\/team%2Fa%20b\/write$/)
  assert.equal(requests[0].body.skip_dedup, true)
  assert.equal(requests[0].body.mem_type, 'semantic')
  assert.equal(fb.confidence, 0.95)
  assert.match(requests[2].url, /namespaces\/team%2Fa%20b\/query$/)
  assert.match(requests[3].url, /namespaces\/team%2Fa%20b\/belief-diff\?node_ids=n1$/)
  assert.match(requests[4].url, /namespaces\/team%2Fa%20b\/gdpr\/erase$/)
})

test('acquisition execution sends review-before-admission and escapes its namespace', async () => {
  mockFetch(() => json({ namespace: 'team/a b', dry_run: false, executed: true, runs: [], connectors: [], plan: {}, summary: {} }))
  await new ContextDB('https://api.example/').namespace('team/a b', 'belief system').acquisitionExecution({
    connectors: [{ id: 'web', type: 'search' }], execute: true, reviewBeforeAdmission: true,
  })
  assert.equal(requests[0].url, 'https://api.example/v1/namespaces/team%2Fa%20b/acquisition/execute')
  assert.deepEqual(requests[0].body, {
    mode: 'belief system', connectors: [{ id: 'web', type: 'search' }],
    execute: true, review_before_admission: true,
  })
})

test('candidate decisions and review worker use the documented mocked transport contract', async () => {
  mockFetch((request) => {
    if (request.url.includes('/candidates?')) return json({ candidates: [{ candidate_id: 'candidate/1' }] })
    if (request.url.endsWith('/approve')) return json({ decision: { status: 'admitted' } })
    if (request.url.endsWith('/cycle')) return json({ dry_run: true, evaluated: 2 })
    return json({ runs: [{ run_id: 'run-1' }] })
  })
  const ns = new ContextDB('https://api.example').namespace('a/b', 'general mode')
  assert.deepEqual(await ns.acquisitionReviewCandidates(), [{ candidate_id: 'candidate/1' }])
  assert.deepEqual(await ns.decideAcquisitionCandidate('candidate/1', 'approve', 'ana', 'verified'), { decision: { status: 'admitted' } })
  assert.deepEqual(await ns.runReviewWorker({ allowedActions: ['validate'] }), { dry_run: true, evaluated: 2 })
  assert.deepEqual(await ns.reviewWorkerRuns(), [{ run_id: 'run-1' }])
  assert.match(requests[0].url, /namespaces\/a%2Fb\/acquisition\/review\/candidates\?mode=general%20mode$/)
  assert.match(requests[1].url, /candidates\/candidate%2F1\/approve$/)
  assert.deepEqual(requests[1].body, { mode: 'general mode', actor: 'ana', note: 'verified' })
  assert.deepEqual(requests[2].body, { execute: false, allowed_actions: ['validate'] })
})

test('review APIs surface HTTP errors and reject unsupported decisions before transport', async () => {
  mockFetch(() => json({ error: 'nope' }, 503))
  const ns = new ContextDB('https://api.example').namespace('n')
  await assert.rejects(ns.acquisitionReviewCandidates(), /acquisitionReviewCandidates failed: 503/)
  await assert.rejects(ns.runReviewWorker(), /runReviewWorker failed: 503/)
  await assert.rejects(ns.decideAcquisitionCandidate('id', 'delete'), /Invalid acquisition decision/)
  assert.equal(requests.length, 2)
})

test('optional bearer token reaches top-level and review requests without changing content type', async () => {
  mockFetch(() => json({ status: 'ok' }))
  const db = new ContextDB('https://api.example', { token: 'secret' })
  await db.ping()
  await db.namespace('ns').runReviewWorker()
  assert.equal(requests[0].headers.get('authorization'), 'Bearer secret')
  assert.equal(requests[1].headers.get('authorization'), 'Bearer secret')
  assert.equal(requests[1].headers.get('content-type'), 'application/json')
})

test('v1.3 branches, provenance, audit verification, and calibration endpoints', async () => {
  mockFetch((req) => {
    if (req.url.endsWith('/branches/exp-1/write')) return json({ node_id: 'b1', admitted: true })
    if (req.url.endsWith('/branches/exp-1/retrieve')) return json({ count: 1, results: [{ id: 'b1', namespace: 'ops', labels: ['Claim'], properties: { text: 'draft' }, score: 0.8 }] })
    if (req.url.includes('/branches/exp-1/diff')) return json({ branch_id: 'exp-1', staged_count: 1, conflicts: [] })
    if (req.url.includes('/branches/exp-1/promote')) return json({ promoted: false, conflicts: [{ reason: 'polarity' }] }, 409)
    if (req.method === 'DELETE' && req.url.includes('/branches/exp-1')) return json({ discarded: 1, branch_id: 'exp-1' })
    if (req.url.endsWith('/audit/verify')) return json({ valid: false, broken_index: 2 }, 409)
    if (req.url.endsWith('/calibration/fit')) return json({ fitted: true, brier_after: 0.14 })
    if (req.url.endsWith('/calibration')) return json({ fitted: true, brier_after: 0.14 })
    return json({ node_id: 'n1', admitted: true })
  })
  const ns = new ContextDB('https://api.example').namespace('ops')
  await ns.write({ content: 'fact', sourceId: 's1', provenance: { agent_id: 'a1', tool_call_id: 'tc-1' } })
  const bw = await ns.branchWrite('exp-1', { content: 'draft', sourceId: 'a1', provenance: { agent_id: 'a1' } })
  assert.equal(bw.nodeId, 'b1')
  assert.equal((await ns.branchRetrieve('exp-1', { text: 'draft' })).length, 1)
  assert.equal((await ns.branchDiff('exp-1')).staged_count, 1)
  assert.equal((await ns.branchPromote('exp-1')).promoted, false)
  assert.equal((await ns.branchDiscard('exp-1', 'abort')).discarded, 1)
  assert.equal((await ns.verifyAuditChain()).valid, false)
  assert.equal((await ns.fitCalibration()).fitted, true)
  assert.equal((await ns.calibration()).brier_after, 0.14)
  assert.equal(requests[0].body.provenance.agent_id, 'a1')
  assert.equal(requests[5].method, 'DELETE')
})

test('v1.7 enterprise parity, virtual views, quorum endorsements, and async OIDC tokenProvider', async () => {
  let seq = 0
  mockFetch((req) => {
    if (req.url.endsWith('/v1/admin/keys') && req.method === 'POST') return json({ key: 'cdb_1_sec', record: { id: '1' } }, 201)
    if (req.url.endsWith('/v1/admin/keys') && req.method === 'GET') return json({ keys: [{ id: '1' }], count: 1 })
    if (req.url.endsWith('/v1/admin/keys/1/revoke')) return json({ revoked: true })
    if (req.url.endsWith('/v1/gdpr/public-keys')) return json({ keys: [{ kid: 'k1' }] })
    if (req.url.endsWith('/v1/gdpr/certificates/verify')) return json({ valid: true, certificate_id: 'c1' })
    if (req.url.endsWith('/v1/admin/kms/rotate')) return json({ tenant: 'acme', new_key_version: 2 })
    if (req.url.endsWith('/v1/views/retrieve')) return json({ results: [{ id: 'n1', layer_namespace: 'prod', layer_weight: 1.5 }] })
    if (req.url.endsWith('/policy') && req.method === 'PUT') return json({ configured: true })
    if (req.url.endsWith('/branches/rel/endorse')) return json({ endorsement_count: 2 })
    if (req.url.includes('/branches/rel/promote')) return json({ promoted: true })
    return json({})
  })

  const db = new ContextDB('https://api.example', { tokenProvider: async () => `oidc-tok-${++seq}` })
  assert.equal((await db.createAPIKey({ tenant: 'acme', name: 'ci', permissions: ['read'] })).key, 'cdb_1_sec')
  assert.equal((await db.listAPIKeys()).length, 1)
  assert.equal((await db.revokeAPIKey('1')).revoked, true)
  assert.equal((await db.gdprPublicKeys()).keys[0].kid, 'k1')
  assert.equal((await db.verifyGDPRCertificate({ certificate_id: 'c1' })).valid, true)
  assert.equal((await db.rotateKMSDEK({ tenant: 'acme', namespaces: ['prod'] })).new_key_version, 2)
  assert.equal((await db.retrieveView({ layers: [{ namespace: 'prod', weight: 1.5 }], text: 'rollout', topK: 5 })).results[0].layer_namespace, 'prod')

  const ns = db.namespace('prod')
  assert.equal((await ns.setGovernancePolicy({ pii_redaction: true })).configured, true)
  assert.equal((await ns.branchEndorse('rel', 'agent-a', 'ok')).endorsement_count, 2)
  assert.equal((await ns.branchPromote('rel', { requiredQuorum: 2, queueBlockedForReview: true })).promoted, true)

  assert.equal(requests[0].headers.get('authorization'), 'Bearer oidc-tok-1')
  assert.equal(requests[1].headers.get('authorization'), 'Bearer oidc-tok-2')
  assert.equal(requests.at(-1).body.required_quorum, 2)
  assert.equal(requests.at(-1).body.queue_blocked_for_review, true)
})
