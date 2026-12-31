<script lang="ts">
  import { onMount, tick } from 'svelte'
  import { normalizeBeliefAudit } from './belief-audit.js'
  import { deleteRankingBaseline, isRankingEval, readRankingBaselines, saveRankingBaseline } from './ranking-baselines.js'
  import { layoutBeliefGraph } from './graph-explorer.js'
  import { buildDSLWorkbenchRequest, scoreBreakdownSegments } from './dsl-workbench.js'
  import { buildReviewQueueQuery, summarizeQuarantinePlan } from './quarantine-triage.js'
  import { appendLiveEvent, buildAPIKeyCreatePayload } from './live-events.js'

  type Metrics = {
    mode: string
    generated_at: string
    health: { status: string; signals: string[] }
    ingest: { total: number; admitted: number; rejected: number; admission_rate: number; rejection_rate: number }
    retrieval: { total: number; errors: number; error_rate: number }
    latency: { p95_ms: number; mean_ms: number }
  }

  type RankingResult = {
    rank: number
    node_id: string
    text?: string
    expected: boolean
    score: number
    similarity_score: number
    confidence_score: number
    recency_score: number
    utility_score: number
    retrieval_source?: string
  }

  type RankingQuery = {
    id: string
    description: string
    namespace: string
    category: string
    expected_rank_cutoff: number
    correct_rank?: number
    reciprocal_rank: number
    passed: boolean
    top_results: RankingResult[]
  }

  type RankingCategory = {
    category: string
    total_queries: number
    passed_queries: number
    failed_queries: number
    pass_rate: number
    mean_reciprocal_rank: number
  }

  type RankingEval = {
    evaluation_id?: string
    generated_at: string
    contextdb_version: string
    corpus: string
    top_k: number
    total_queries: number
    passed_queries: number
    failed_queries: number
    mean_reciprocal_rank: number
    categories: RankingCategory[]
    queries: RankingQuery[]
  }

  type SearchResult = {
    id: string
    labels?: string[]
    text?: string
    source_id?: string
    confidence?: number
    match_reason: string
  }

  type EpistemicsSource = {
    external_id?: string
    labels?: string[]
    effective_credibility: number
    credibility_variance: number
    alpha?: number
    beta?: number
    claims_asserted?: number
    claims_validated?: number
    claims_refuted?: number
    updated_at?: string
  }

  type TimelinePoint = {
    time: string
    confidence?: number
    version?: number
    source_credibility?: number
    action?: string
    reason?: string
    node_id?: string
  }

  type ContradictionPath = {
    direction: string
    relation: string
    claim_id: string
    claim_text?: string
    other_node_id: string
    other_text?: string
    other_source_id?: string
    edge_weight: number
    severity: string
    confidence_gap: number
  }

  type GraphContextNode = {
    node_id: string
    text?: string
    source_id?: string
    labels?: string[]
    relation: string
    direction: string
    edge_type: string
    edge_weight: number
    confidence: number
    valid_from?: string
  }

  type EpistemicsSummary = {
    node_id: string
    namespace: string
    text?: string
    labels?: string[]
    source: EpistemicsSource
    confidence_timeline: TimelinePoint[]
    source_trust_timeline: TimelinePoint[]
    contradiction_paths: ContradictionPath[]
    graph_context: GraphContextNode[]
    counts: {
      supporters: number
      contradictors: number
      provenance: number
      graph_neighbors: number
      source_trust_points: number
      confidence_versions: number
    }
  }

  type BeliefAudit = {
    Node?: { ID: string; Confidence?: number; Version?: number; Labels?: string[]; Properties?: Record<string, unknown> }
    Source?: Record<string, unknown> | null
    Supporters?: unknown[]
    Contradictors?: unknown[]
    ProvenanceChain?: unknown[]
    ConfidenceHistory?: unknown[]
    AuditedAt?: string
    epistemics?: EpistemicsSummary
  }

  type RankExplanation = {
    margin: number
    summary: string
    factors: { factor: string; node_contribution: number; other_contribution: number; delta: number }[]
  }

  let activeTab = $state('metrics')
  let authToken = $state('')
  let authStatus = $state('')
  let metrics = $state<Metrics | null>(null)
  let metricsError = $state('')
  let ranking = $state<RankingEval | null>(null)
  let rankingError = $state('')
  let rankingTopK = $state('5')
  let selectedQueryID = $state('')
  let baselineName = $state('')
  let baseline = $state<RankingEval | null>(null)
  let baselines = $state<{ id: string; name: string; saved_at: string; report: RankingEval }[]>([])
  let selectedBaselineID = $state('')
  let baselineMessage = $state('')
  let searchNamespace = $state('default')
  let searchQuery = $state('')
  let searchLimit = $state('10')
  let searchResults = $state<SearchResult[]>([])
  let searchMessage = $state('')
  let debugNamespace = $state('default')
  let debugID = $state('')
  let debugEvaluationID = $state('')
  let debugAudit = $state<BeliefAudit | null>(null)
  let debugOutput = $state(
    'Enter a namespace and node ID to inspect source, support, contradictions, provenance, and confidence history.'
  )
  let compareLeft = $state('')
  let compareRight = $state('')
  let compareQuery = $state('')
  let compareOutput = $state('Select two search results or paste node IDs to compare ranking factors.')
  let compareSummary = $state('')
  let feedbackMessage = $state('')
  let opsNamespace = $state('default')
  let opsMessage = $state('')
  let reviewStatusFilter = $state('')
  let reviewOwnerFilter = $state('')
  let reviewSourceFilter = $state('')
  let reviewItems = $state<Record<string, unknown>[]>([])
  let acqCandidates = $state<Record<string, unknown>[]>([])
  let pendingWrites = $state<Record<string, unknown>[]>([])
  let quarantineMinRefutations = $state('1')
  let quarantineMaxCredibility = $state('0.5')
  let quarantinePlan = $state<Record<string, unknown> | null>(null)
  let quarantineMessage = $state('')
  let graphNamespace = $state('default')
  let graphData = $state<ReturnType<typeof layoutBeliefGraph> | null>(null)
  let graphSelectedNode = $state<Record<string, unknown> | null>(null)
  let graphMessage = $state('')
  let dslNamespace = $state('default')
  let dslQuery = $state('search "deployment" | top 10')
  let dslMaxTokens = $state('800')
  let dslExcludeSources = $state('')
  let dslResponse = $state<Record<string, unknown> | null>(null)
  let dslMessage = $state('')
  let timeTravelAsOf = $state(new Date().toISOString().slice(0, 19) + 'Z')
  let timeTravelOutput = $state('')
  let liveStreamConnected = $state(false)
  let liveStreamStatus = $state('Disconnected')
  let liveEvents = $state<Record<string, unknown>[]>([])
  let liveStreamAbort: AbortController | null = null
  let apiKeys = $state<Record<string, unknown>[]>([])
  let apiKeyMessage = $state('')
  let newKeyTenant = $state('default')
  let newKeyName = $state('')
  let newKeyTTL = $state('86400')
  let newKeyPermRead = $state(true)
  let newKeyPermWrite = $state(false)
  let newKeyPermAdmin = $state(false)
  let createdRawKey = $state('')

  const tabs = ['metrics', 'graph', 'dsl', 'operations', 'keys', 'debugger', 'compare', 'ranking'] as const

  function adminFetch(input: string, init: RequestInit = {}) {
    const headers = new Headers(init.headers)
    if (authToken.trim()) {
      headers.set('Authorization', `Bearer ${authToken.trim()}`)
    }
    return fetch(input, { ...init, headers })
  }

  function saveAuthToken() {
    try {
      if (authToken.trim()) {
        window.sessionStorage.setItem('contextdb_admin_token', authToken.trim())
        authStatus = 'Token saved for this browser session.'
      } else {
        window.sessionStorage.removeItem('contextdb_admin_token')
        authStatus = 'Token cleared.'
      }
    } catch {
      authStatus = 'Session storage unavailable; token kept in memory.'
    }
    refreshMetrics()
  }
  const percent = (value = 0) => `${Math.round(value * 1000) / 10}%`
  const ms = (value = 0) => `${value.toFixed(2)} ms`
  const score = (value = 0) => value.toFixed(3)
  const width = (value = 0) => `${Math.max(0, Math.min(100, value * 100))}%`
  const rankText = (query: RankingQuery) => query.correct_rank ? `#${query.correct_rank}` : 'miss'
  const topResult = (query: RankingQuery | null) => query?.top_results?.[0]
  const resultLabel = (result?: RankingResult) => result?.text || result?.node_id || 'No result'
  const shortID = (value = '') => value.length > 12 ? `${value.slice(0, 8)}...${value.slice(-4)}` : value
  const formatDate = (value = '') => value ? new Date(value).toLocaleString() : 'n/a'
  const credibilityLabel = (value = 0) => value >= 0.8 ? 'trusted' : value >= 0.45 ? 'mixed' : 'low trust'
  const timelineLeft = (index: number, total: number) => total <= 1 ? '50%' : `${(index / (total - 1)) * 100}%`
  const timelineValue = (point: TimelinePoint) => point.source_credibility ?? point.confidence ?? 0
  const timelineTitle = (point: TimelinePoint) => `${formatDate(point.time)} · ${score(timelineValue(point))}${point.action ? ` · ${point.action}` : ''}`

  const selectedQuery = $derived(
    ranking?.queries.find((query) => query.id === selectedQueryID) || ranking?.queries[0] || null
  )
  $effect(() => {
    if (ranking && !selectedQueryID && ranking.queries.length > 0) {
      selectedQueryID = ranking.queries[0].id
    }
  })
  const baselineDelta = $derived(
    baseline && ranking ? {
      mrr: ranking.mean_reciprocal_rank - baseline.mean_reciprocal_rank,
      passed: ranking.passed_queries - baseline.passed_queries,
      failed: ranking.failed_queries - baseline.failed_queries
    } : null
  )

  async function refreshMetrics() {
    try {
      const response = await adminFetch('/admin/api/metrics')
      const text = await response.text()
      if (!response.ok) throw new Error(text || response.statusText)
      metrics = JSON.parse(text)
      metricsError = ''
    } catch (error) {
      metricsError = String(error instanceof Error ? error.message : error)
    }
  }

  async function runRankingEval() {
    rankingError = 'Running ranking evaluation...'
    try {
      const params = new URLSearchParams({ top_k: rankingTopK.trim() || '5' })
      const response = await adminFetch(`/admin/api/ranking-eval?${params}`)
      const text = await response.text()
      if (!response.ok) throw new Error(text || response.statusText)
      ranking = JSON.parse(text)
      if (!isRankingEval(ranking)) throw new Error('Ranking evaluation returned an invalid report.')
      selectedQueryID = ranking?.queries[0]?.id || ''
      const saved = saveRankingBaseline(window.localStorage, ranking)
      baselines = saved.entries
      baselineMessage = saved.saved ? 'Saved this run in browser history.' : 'This run could not be saved in browser storage.'
      rankingError = ''
    } catch (error) {
      rankingError = String(error instanceof Error ? error.message : error)
    }
  }

  async function loadBaseline(event: Event) {
    const input = event.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    if (!file) return
    try {
      const parsed = JSON.parse(await file.text())
      if (!isRankingEval(parsed)) throw new Error('This file is not a valid ranking evaluation report.')
      baseline = parsed
      baselineName = file.name
      selectedBaselineID = ''
    } catch (error) {
      baselineName = ''
      baseline = null
      rankingError = String(error instanceof Error ? error.message : error)
    }
  }

  async function runSearch() {
    searchMessage = 'Searching...'
    searchResults = []
    try {
      const params = new URLSearchParams({
        ns: searchNamespace.trim(),
        q: searchQuery.trim(),
        limit: searchLimit.trim(),
      })
      const response = await adminFetch(`/admin/api/search?${params}`)
      const text = await response.text()
      if (!response.ok) throw new Error(text || response.statusText)
      const data = JSON.parse(text)
      searchResults = data.results || []
      searchMessage = searchResults.length === 0 ? 'No matching nodes.' : ''
    } catch (error) {
      searchMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function inspectResult(result: SearchResult) {
    activeTab = 'debugger'
    debugNamespace = searchNamespace
    debugID = result.id
    debugEvaluationID = ''
    await tick()
    await inspectNode()
  }

  async function inspectRankingResult(result: RankingResult | undefined, query: RankingQuery | null) {
    if (!query || !result?.node_id) {
      rankingError = 'This query has no inspectable top result.'
      return
    }
    activeTab = 'debugger'
    debugNamespace = query.namespace
    debugID = result.node_id
    debugEvaluationID = ranking?.evaluation_id || ''
    await tick()
    await inspectNode()
  }

  function selectBaseline(event: Event) {
    const id = (event.currentTarget as HTMLSelectElement).value
    selectedBaselineID = id
    const entry = baselines.find((candidate) => candidate.id === id)
    baseline = entry?.report || null
    baselineName = entry?.name || ''
    baselineMessage = entry ? `Comparing with saved run from ${formatDate(entry.saved_at)}.` : ''
  }

  function removeSelectedBaseline() {
    if (!selectedBaselineID) return
    const deleted = deleteRankingBaseline(window.localStorage, selectedBaselineID)
    baselines = deleted.entries
    baseline = null
    baselineName = ''
    selectedBaselineID = ''
    baselineMessage = deleted.saved ? 'Removed saved baseline.' : 'Baseline was removed for this page, but browser storage is unavailable.'
  }

  function addCompareTarget(result: SearchResult) {
    activeTab = 'compare'
    if (!compareLeft || compareLeft === result.id) {
      compareLeft = result.id
      return
    }
    compareRight = result.id
  }

  async function inspectNode() {
    debugOutput = 'Loading...'
    debugAudit = null
    try {
      const params = new URLSearchParams({ ns: debugNamespace.trim(), id: debugID.trim() })
      if (debugEvaluationID) params.set('evaluation_id', debugEvaluationID)
      const response = await adminFetch(`/admin/api/belief?${params}`)
      const text = await response.text()
      if (!response.ok) {
        if (response.status === 404) throw new Error(`Node ${debugID.trim()} is no longer available in namespace ${debugNamespace.trim()}.`)
        throw new Error(text || response.statusText)
      }
      debugAudit = normalizeBeliefAudit(JSON.parse(text))
      debugOutput = JSON.stringify(debugAudit, null, 2)
    } catch (error) {
      debugOutput = String(error instanceof Error ? error.message : error)
    }
  }

  async function inspectGraphNode(node: GraphContextNode) {
    debugID = node.node_id
    await inspectNode()
  }

  function compareContradiction(path: ContradictionPath) {
    activeTab = 'compare'
    searchNamespace = debugNamespace
    compareLeft = path.claim_id
    compareRight = path.other_node_id
    compareQuery = path.claim_text || path.other_text || ''
  }

  async function compareRank() {
    compareOutput = 'Comparing...'
    compareSummary = ''
    try {
      const response = await adminFetch('/admin/api/explain-rank', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          namespace: searchNamespace.trim(),
          node_id: compareLeft.trim(),
          other_node_id: compareRight.trim(),
          text: compareQuery.trim(),
          max_depth: 2,
        }),
      })
      const text = await response.text()
      if (!response.ok) throw new Error(text || response.statusText)
      const data: RankExplanation = JSON.parse(text)
      compareSummary = data.summary
      compareOutput = JSON.stringify(data, null, 2)
    } catch (error) {
      compareOutput = String(error instanceof Error ? error.message : error)
    }
  }

  async function sendClaimFeedback(action: 'validate' | 'refute' | 'useful' | 'stale') {
    if (!debugNamespace.trim() || !debugID.trim()) return
    feedbackMessage = `Applying ${action}...`
    try {
      const response = await adminFetch('/admin/api/feedback', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          namespace: debugNamespace.trim(),
          node_id: debugID.trim(),
          action,
          reason: action === 'refute' || action === 'stale' ? 'operator admin action' : '',
          quality: action === 'useful' ? 4 : 0,
        }),
      })
      const text = await response.text()
      if (!response.ok) throw new Error(text || response.statusText)
      feedbackMessage = `Applied ${action}.`
      await inspectNode()
    } catch (error) {
      feedbackMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function refreshOperations() {
    opsMessage = 'Loading operations...'
    try {
      const ns = encodeURIComponent(opsNamespace.trim() || 'default')
      const queueURL = buildReviewQueueQuery({
        namespace: opsNamespace,
        status: reviewStatusFilter,
        owner: reviewOwnerFilter,
        sourceId: reviewSourceFilter,
      })
      const [qResp, cResp, pResp] = await Promise.all([
        adminFetch(queueURL),
        adminFetch(`/admin/api/acquisition/candidates?ns=${ns}`),
        adminFetch(`/admin/api/recovery/pending?ns=${ns}`),
      ])
      if (!qResp.ok) throw new Error(await qResp.text())
      if (!cResp.ok) throw new Error(await cResp.text())
      if (!pResp.ok) throw new Error(await pResp.text())
      reviewItems = (await qResp.json()).items || []
      acqCandidates = (await cResp.json()).candidates || []
      pendingWrites = (await pResp.json()).pending || []
      opsMessage = `Loaded ${reviewItems.length} review items, ${acqCandidates.length} candidates, ${pendingWrites.length} pending writes.`
    } catch (error) {
      opsMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function runQuarantine(execute: boolean) {
    quarantineMessage = execute ? 'Applying source quarantine...' : 'Previewing quarantine plan...'
    try {
      const resp = await adminFetch('/admin/api/quarantine', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          namespace: opsNamespace.trim() || 'default',
          min_refutations: Number(quarantineMinRefutations) || 1,
          max_credibility: Number(quarantineMaxCredibility) || 0.5,
          execute,
          reason: 'admin quarantine triage',
        }),
      })
      if (!resp.ok) throw new Error(await resp.text())
      quarantinePlan = await resp.json()
      const sum = summarizeQuarantinePlan(quarantinePlan)
      quarantineMessage = `${sum.dryRun ? 'Dry-run' : 'Executed'}: ${sum.totalCandidates} candidate(s), ${sum.quarantinedCount} quarantined.`
    } catch (error) {
      quarantineMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function rollbackQuarantine(sourceId: string) {
    quarantineMessage = `Rolling back quarantine for ${sourceId}...`
    try {
      const resp = await adminFetch('/admin/api/quarantine', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          namespace: opsNamespace.trim() || 'default',
          source_id: sourceId,
          rollback: true,
        }),
      })
      if (!resp.ok) throw new Error(await resp.text())
      quarantineMessage = `Rolled back quarantine label on ${sourceId}.`
      await runQuarantine(false)
    } catch (error) {
      quarantineMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function loadGraphExplorer() {
    graphMessage = 'Loading belief graph...'
    try {
      const ns = encodeURIComponent(graphNamespace.trim() || 'default')
      const resp = await adminFetch(`/admin/api/graph?ns=${ns}&limit=60`)
      if (!resp.ok) throw new Error(await resp.text())
      const raw = await resp.json()
      graphData = layoutBeliefGraph(raw)
      graphSelectedNode = graphData.nodes[0] || null
      graphMessage = `Loaded ${graphData.nodes.length} nodes, ${graphData.edges.length} edges, ${graphData.contradictionClusters.length} contradiction cluster(s).`
    } catch (error) {
      graphMessage = String(error instanceof Error ? error.message : error)
    }
  }

  function inspectFromGraph(nodeId: string) {
    debugNamespace = graphNamespace.trim() || 'default'
    debugID = nodeId
    activeTab = 'debugger'
    inspectNode()
  }

  async function runDSLWorkbench() {
    dslMessage = 'Executing DSL query...'
    try {
      const payload = buildDSLWorkbenchRequest({
        namespace: dslNamespace,
        query: dslQuery,
        maxTokens: dslMaxTokens,
        excludeSources: dslExcludeSources,
      })
      const resp = await adminFetch('/admin/api/dsl', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      if (!resp.ok) throw new Error(await resp.text())
      dslResponse = await resp.json()
      const count = Number(dslResponse?.count || 0)
      dslMessage = `Returned ${count} result(s)${dslResponse?.token_budget ? ` (${dslResponse.tokens_used}/${dslResponse.token_budget} tokens)` : ''}.`
    } catch (error) {
      dslMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function resolveReviewItem(reviewId: string, status: 'resolved' | 'snoozed') {
    try {
      const resp = await adminFetch('/admin/api/review/decisions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ namespace: opsNamespace.trim() || 'default', review_id: reviewId, status, note: 'admin dashboard' }),
      })
      if (!resp.ok) throw new Error(await resp.text())
      await refreshOperations()
    } catch (error) {
      opsMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function decideCandidate(candidateId: string, action: 'approve' | 'reject') {
    try {
      const resp = await adminFetch(`/admin/api/acquisition/candidates/${encodeURIComponent(candidateId)}/${action}`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ namespace: opsNamespace.trim() || 'default', actor: 'admin-ui', note: action }),
      })
      if (!resp.ok) throw new Error(await resp.text())
      await refreshOperations()
    } catch (error) {
      opsMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function reconcileRecovery() {
    try {
      const resp = await adminFetch('/admin/api/recovery/reconcile', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ namespace: opsNamespace.trim() || 'default' }),
      })
      if (!resp.ok) throw new Error(await resp.text())
      await refreshOperations()
    } catch (error) {
      opsMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function runTimeTravel() {
    timeTravelOutput = 'Querying...'
    try {
      const params = new URLSearchParams({ ns: opsNamespace.trim() || 'default', asof: timeTravelAsOf.trim() })
      const resp = await adminFetch(`/admin/api/timetravel?${params}`)
      const text = await resp.text()
      if (!resp.ok) throw new Error(text || resp.statusText)
      timeTravelOutput = JSON.stringify(JSON.parse(text), null, 2)
    } catch (error) {
      timeTravelOutput = String(error instanceof Error ? error.message : error)
    }
  }

  function disconnectLiveEvents() {
    if (liveStreamAbort) {
      liveStreamAbort.abort()
      liveStreamAbort = null
    }
    liveStreamConnected = false
    liveStreamStatus = 'Disconnected'
  }

  async function toggleLiveEvents(ns: string) {
    if (liveStreamConnected) {
      disconnectLiveEvents()
      return
    }
    const targetNS = ns.trim() || 'default'
    liveStreamAbort = new AbortController()
    liveStreamConnected = true
    liveStreamStatus = `Streaming ${targetNS}...`
    try {
      const params = new URLSearchParams({ ns: targetNS, limit: '25' })
      const resp = await adminFetch(`/admin/api/events/stream?${params}`, {
        headers: { Accept: 'text/event-stream' },
        signal: liveStreamAbort.signal,
      })
      if (!resp.ok || !resp.body) {
        throw new Error(await resp.text() || resp.statusText)
      }
      const reader = resp.body.getReader()
      const decoder = new TextDecoder()
      let buf = ''
      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buf += decoder.decode(value, { stream: true })
        let idx = buf.indexOf('\n')
        while (idx !== -1) {
          const line = buf.slice(0, idx).trim()
          buf = buf.slice(idx + 1)
          if (line.startsWith('data: ')) {
            try {
              const ev = JSON.parse(line.slice(6)) as Record<string, unknown>
              liveEvents = appendLiveEvent(liveEvents, ev, 40)
            } catch {
              // ignore non-JSON keepalive payloads
            }
          }
          idx = buf.indexOf('\n')
        }
      }
    } catch (error) {
      if (!(error instanceof DOMException && error.name === 'AbortError')) {
        liveStreamStatus = String(error instanceof Error ? error.message : error)
      }
    } finally {
      liveStreamConnected = false
      liveStreamAbort = null
    }
  }

  async function refreshAPIKeys() {
    apiKeyMessage = 'Loading API keys...'
    try {
      const resp = await adminFetch('/admin/api/keys')
      const text = await resp.text()
      if (!resp.ok) throw new Error(text || resp.statusText)
      const data = JSON.parse(text)
      apiKeys = data.keys || []
      apiKeyMessage = `${apiKeys.length} key(s) found.`
    } catch (error) {
      apiKeyMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function createAPIKey() {
    createdRawKey = ''
    apiKeyMessage = 'Issuing key...'
    try {
      const payload = buildAPIKeyCreatePayload({
        tenant: newKeyTenant,
        name: newKeyName,
        read: newKeyPermRead,
        write: newKeyPermWrite,
        admin: newKeyPermAdmin,
        ttlSeconds: newKeyTTL,
      })
      const resp = await adminFetch('/admin/api/keys', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(payload),
      })
      const text = await resp.text()
      if (!resp.ok) throw new Error(text || resp.statusText)
      const data = JSON.parse(text)
      createdRawKey = String(data.key || '')
      newKeyName = ''
      apiKeyMessage = `Issued key ${data.record?.prefix || ''}. Copy the secret now; it will not be shown again.`
      await refreshAPIKeys()
    } catch (error) {
      apiKeyMessage = String(error instanceof Error ? error.message : error)
    }
  }

  async function revokeAPIKey(keyID: string) {
    apiKeyMessage = `Revoking ${keyID}...`
    try {
      const resp = await adminFetch(`/admin/api/keys/${encodeURIComponent(keyID)}/revoke`, { method: 'POST' })
      const text = await resp.text()
      if (!resp.ok) throw new Error(text || resp.statusText)
      apiKeyMessage = `Revoked key ${keyID}.`
      await refreshAPIKeys()
    } catch (error) {
      apiKeyMessage = String(error instanceof Error ? error.message : error)
    }
  }

  onMount(() => {
    try {
      authToken = window.sessionStorage.getItem('contextdb_admin_token') || ''
    } catch {
      authToken = ''
    }
    baselines = readRankingBaselines(window.localStorage)
    if (baselines[0]) {
      baseline = baselines[0].report
      baselineName = baselines[0].name
      selectedBaselineID = baselines[0].id
    }
    refreshMetrics()
    return () => {
      window.clearInterval(interval)
      disconnectLiveEvents()
    }
  })

  const interval = window.setInterval(refreshMetrics, 5000)
</script>

<svelte:window onbeforeunload={() => { window.clearInterval(interval); disconnectLiveEvents() }} />

<main class="shell">
  <header class="topbar">
    <div>
      <h1>contextdb admin</h1>
      <p>Operator dashboard for metrics, review queues, acquisition approvals, recovery, and belief inspection.</p>
    </div>
    <div class="auth-bar">
      <label>
        Bearer Token
        <input type="password" bind:value={authToken} placeholder="tenant:admin:secret" autocomplete="off" />
      </label>
      <button type="button" class="ghost" onclick={saveAuthToken}>Apply</button>
      {#if authStatus}<small>{authStatus}</small>{/if}
    </div>
    <div class="health">
      <span>Health</span>
      <strong>{metrics?.health.status || 'loading'}</strong>
      <small>{metrics?.generated_at || 'waiting for metrics'}</small>
    </div>
  </header>

  <nav class="tabs" aria-label="Admin workspace">
    {#each tabs as tab}
      <button type="button" class={{ active: activeTab === tab }} onclick={() => { activeTab = tab; if (tab === 'operations') refreshOperations(); if (tab === 'graph') loadGraphExplorer(); if (tab === 'keys') refreshAPIKeys(); }}>
        {tab === 'ranking' ? 'Ranking Evaluation' : tab === 'metrics' ? 'Metrics' : tab === 'graph' ? 'Graph Explorer' : tab === 'dsl' ? 'DSL Workbench' : tab === 'operations' ? 'Operations' : tab === 'keys' ? 'API Keys' : tab === 'debugger' ? 'Belief Debugger' : 'Explain Rank'}
      </button>
    {/each}
  </nav>

  {#if activeTab === 'ranking'}
    <section class="ranking-workspace" aria-labelledby="ranking-heading">
      <div class="section-heading">
        <div>
          <h2 id="ranking-heading">Ranking Evaluation</h2>
          <p>Representative corpus score drift, pass/fail posture, and query-level evidence.</p>
        </div>
        <div class="ranking-actions">
          <label>
            Top K
            <select bind:value={rankingTopK}>
              <option value="3">3</option>
              <option value="5">5</option>
              <option value="10">10</option>
              <option value="25">25</option>
            </select>
          </label>
          <label class="file-control">
            Baseline JSON
            <input type="file" accept="application/json,.json" onchange={loadBaseline} />
          </label>
          <button type="button" onclick={runRankingEval}>Run Eval</button>
        </div>
      </div>

      {#if rankingError}
        <p class={{ muted: rankingError.includes('Running'), error: !rankingError.includes('Running') }}>{rankingError}</p>
      {/if}
      <div class="baseline-history" aria-live="polite">
        <label>
          Saved browser baseline
          <select value={selectedBaselineID} onchange={selectBaseline}>
            <option value="">Choose a saved run</option>
            {#each baselines as entry}
              <option value={entry.id}>{entry.name}</option>
            {/each}
          </select>
        </label>
        <button type="button" class="ghost" disabled={!selectedBaselineID} onclick={removeSelectedBaseline}>Delete saved baseline</button>
        <p class="muted">{baselineMessage || `${baselines.length} saved runs on this browser (up to 12).`}</p>
      </div>

      <div class="rank-summary">
        <article>
          <span>MRR</span>
          <strong>{score(ranking?.mean_reciprocal_rank)}</strong>
          <small>{baselineDelta ? `${baselineDelta.mrr >= 0 ? '+' : ''}${score(baselineDelta.mrr)} vs ${baselineName}` : 'current run'}</small>
        </article>
        <article>
          <span>Passed</span>
          <strong>{ranking?.passed_queries ?? 0}/{ranking?.total_queries ?? 0}</strong>
          <small>{ranking ? percent(ranking.passed_queries / ranking.total_queries) : 'waiting'}</small>
        </article>
        <article>
          <span>Failed</span>
          <strong>{ranking?.failed_queries ?? 0}</strong>
          <small>{baselineDelta ? `${baselineDelta.failed >= 0 ? '+' : ''}${baselineDelta.failed} vs baseline` : 'cutoff-aware'}</small>
        </article>
        <article>
          <span>Corpus</span>
          <strong>{ranking?.corpus || 'representative'}</strong>
          <small>{ranking?.generated_at || 'not run yet'}</small>
        </article>
      </div>

      <div class="ranking-grid">
        <section class="panel category-panel">
          <h3>Category Health</h3>
          {#each ranking?.categories || [] as category}
            <div class="category-row">
              <div>
                <strong>{category.category}</strong>
                <span>{category.passed_queries}/{category.total_queries} passed · MRR {score(category.mean_reciprocal_rank)}</span>
              </div>
              <div class="bar-track"><span style={`width:${width(category.pass_rate)}`}></span></div>
            </div>
          {/each}
        </section>

        <section class="panel diff-panel">
          <h3>Release Diff</h3>
          {#if baselineDelta}
            <dl>
              <div><dt>MRR delta</dt><dd>{baselineDelta.mrr >= 0 ? '+' : ''}{score(baselineDelta.mrr)}</dd></div>
              <div><dt>Passed delta</dt><dd>{baselineDelta.passed >= 0 ? '+' : ''}{baselineDelta.passed}</dd></div>
              <div><dt>Failed delta</dt><dd>{baselineDelta.failed >= 0 ? '+' : ''}{baselineDelta.failed}</dd></div>
            </dl>
          {:else}
            <p class="muted">Load a previous `ranking-eval-v*.json` artifact to compare this run in the browser.</p>
          {/if}
        </section>
      </div>

      <div class="ranking-main">
        <section class="panel query-table">
          <div class="table-head">
            <span>Query</span>
            <span>Category</span>
            <span>Status</span>
            <span>Rank</span>
            <span>MRR</span>
            <span>Top result</span>
            <span>Score</span>
          </div>
          {#each ranking?.queries || [] as query}
            <button type="button" class={['query-row', selectedQuery?.id === query.id && 'selected']} onclick={() => (selectedQueryID = query.id)}>
              <span>
                <strong>{query.id}</strong>
                <small>{query.description}</small>
              </span>
              <span>{query.category}</span>
              <span class={{ pass: query.passed, fail: !query.passed }}>{query.passed ? 'pass' : 'fail'}</span>
              <span>{rankText(query)} / {query.expected_rank_cutoff}</span>
              <span>{score(query.reciprocal_rank)}</span>
              <span>{resultLabel(topResult(query))}</span>
              <span>{score(topResult(query)?.score)}</span>
            </button>
          {/each}
        </section>

        <aside class="panel query-detail">
          <h3>{selectedQuery?.id || 'Select a query'}</h3>
          {#if selectedQuery}
            <p>{selectedQuery.description}</p>
            <div class="detail-meta">
              <span>{selectedQuery.namespace}</span>
              <span>{selectedQuery.category}</span>
              <span>{selectedQuery.passed ? 'pass' : 'fail'}</span>
            </div>
            {#if topResult(selectedQuery)}
              <h4>Top Result</h4>
              <strong class="result-title">{resultLabel(topResult(selectedQuery))}</strong>
              <button type="button" class="ghost inspect-top-result" onclick={() => inspectRankingResult(topResult(selectedQuery), selectedQuery)}>Inspect top result</button>
              <div class="score-bars">
                <div><span>Similarity</span><div class="bar-track"><span style={`width:${width(topResult(selectedQuery)?.similarity_score)}`}></span></div></div>
                <div><span>Confidence</span><div class="bar-track"><span style={`width:${width(topResult(selectedQuery)?.confidence_score)}`}></span></div></div>
                <div><span>Recency</span><div class="bar-track"><span style={`width:${width(topResult(selectedQuery)?.recency_score)}`}></span></div></div>
                <div><span>Utility</span><div class="bar-track"><span style={`width:${width(topResult(selectedQuery)?.utility_score)}`}></span></div></div>
              </div>
            {/if}
            <pre>{JSON.stringify(selectedQuery, null, 2)}</pre>
          {/if}
        </aside>
      </div>
    </section>
  {/if}

  {#if activeTab === 'metrics'}
    <section class="dashboard" aria-labelledby="metrics-heading">
      <div class="section-heading">
        <div>
          <h2 id="metrics-heading">Metrics</h2>
          <p>Runtime health, traffic, and latency from the local process.</p>
        </div>
        <button type="button" onclick={refreshMetrics}>Refresh</button>
      </div>
      <div class="metrics-grid">
        <article class="metric"><span>Mode</span><strong>{metrics?.mode || 'embedded'}</strong><small>Runtime store profile</small></article>
        <article class="metric"><span>Ingest Total</span><strong>{metrics?.ingest.total ?? 0}</strong><small>{percent(metrics?.ingest.admission_rate)} admitted</small></article>
        <article class="metric"><span>Retrieval Total</span><strong>{metrics?.retrieval.total ?? 0}</strong><small>{percent(metrics?.retrieval.error_rate)} error rate</small></article>
        <article class="metric"><span>P95 Latency</span><strong>{ms(metrics?.latency.p95_ms)}</strong><small>Mean {ms(metrics?.latency.mean_ms)}</small></article>
      </div>
      <div class="metrics-detail">
        <div class="panel bars">
          <div><div class="bar-label"><span>Admitted</span><span>{metrics?.ingest.admitted ?? 0} / {metrics?.ingest.total ?? 0}</span></div><div class="bar-track"><span style={`width:${width(metrics?.ingest.admission_rate)}`}></span></div></div>
          <div><div class="bar-label"><span>Rejected</span><span>{metrics?.ingest.rejected ?? 0} / {metrics?.ingest.total ?? 0}</span></div><div class="bar-track warn"><span style={`width:${width(metrics?.ingest.rejection_rate)}`}></span></div></div>
          <div><div class="bar-label"><span>Retrieval errors</span><span>{metrics?.retrieval.errors ?? 0} / {metrics?.retrieval.total ?? 0}</span></div><div class="bar-track warn"><span style={`width:${width(metrics?.retrieval.error_rate)}`}></span></div></div>
        </div>
        <div class="panel">
          <h3>Signals</h3>
          {#if metricsError}<p class="error">{metricsError}</p>{:else}<ul class="signals">{#each metrics?.health.signals || ['Loading metrics...'] as signal}<li>{signal}</li>{/each}</ul>{/if}
          <pre>{metrics ? JSON.stringify(metrics, null, 2) : 'Loading /admin/api/metrics...'}</pre>
        </div>
      </div>
    </section>
  {/if}

  {#if activeTab === 'graph'}
    <section class="graph-explorer" aria-labelledby="graph-heading">
      <div class="section-heading">
        <div>
          <h2 id="graph-heading">Belief Graph & Contradiction Explorer</h2>
          <p>Inspect claim neighborhoods, contradiction clusters, derived_from chains, and source credibility overlays.</p>
        </div>
        <div class="search-row">
          <label>Namespace<input bind:value={graphNamespace} autocomplete="off" /></label>
          <button type="button" onclick={loadGraphExplorer}>Load Graph</button>
          <button type="button" class="ghost" onclick={() => toggleLiveEvents(graphNamespace)}>{liveStreamConnected ? 'Stop Live SSE' : 'Stream Live SSE'}</button>
        </div>
      </div>
      {#if graphMessage}<p class="muted">{graphMessage}</p>{/if}

      <div class="ranking-grid">
        <section class="panel">
          <div class="panel-title">
            <h3>Neighborhood Canvas</h3>
            <span class="graph-legend">Red dashed: contradicts · Amber: derived_from · Teal: supports</span>
          </div>
          {#if graphData && graphData.nodes.length > 0}
            <svg class="belief-svg" viewBox={`0 0 ${graphData.width} ${graphData.height}`} role="img" aria-label="Belief graph explorer">
              {#each graphData.edges as edge}
                <line x1={edge.x1} y1={edge.y1} x2={edge.x2} y2={edge.y2} class={`graph-edge ${edge.kind}`} />
              {/each}
              {#each graphData.nodes as node}
                <g class="graph-node" onclick={() => (graphSelectedNode = node)} onkeydown={(e) => { if (e.key === 'Enter' || e.key === ' ') graphSelectedNode = node }} role="button" tabindex="0">
                  <circle cx={node.x} cy={node.y} r="18" class={`tier-${node.credibilityTier}`} />
                  <text x={node.x} y={node.y + 4} text-anchor="middle" class="node-conf">{Math.round((node.confidence || 0) * 100)}</text>
                  <text x={node.x} y={node.y + 32} text-anchor="middle" class="node-label">{String(node.source_id || node.id).slice(0, 14)}</text>
                </g>
              {/each}
            </svg>
          {:else}
            <p class="muted">No active nodes in this namespace yet. Click Load Graph to fetch.</p>
          {/if}
        </section>

        <section class="panel">
          <h3>Selected Claim & Clusters</h3>
          {#if graphSelectedNode}
            <article class="result">
              <div>
                <strong>{graphSelectedNode.text || graphSelectedNode.id}</strong>
                <span>source {graphSelectedNode.source_id || 'unknown'} · credibility {Number(graphSelectedNode.source_credibility || 0).toFixed(2)} · confidence {Number(graphSelectedNode.confidence || 0).toFixed(2)}</span>
              </div>
              <button type="button" class="ghost" onclick={() => inspectFromGraph(String(graphSelectedNode?.id || ''))}>Open in Debugger</button>
            </article>
          {/if}
          <h4>Contradiction Clusters ({graphData?.contradictionClusters.length ?? 0})</h4>
          {#each graphData?.contradictionClusters || [] as cluster}
            <p class="muted">{cluster.id} · {cluster.node_ids.length} claims · {cluster.edges} edge(s)</p>
          {/each}
          <h4>Derived Chains ({graphData?.derivedChains.length ?? 0})</h4>
          {#each graphData?.derivedChains || [] as chain}
            <p class="muted">depth {chain.length}: {chain.node_ids.map((id) => id.slice(0, 8)).join(' -> ')}</p>
          {/each}
        </section>
      </div>
    </section>
  {/if}

  {#if activeTab === 'dsl'}
    <section class="dsl-workbench" aria-labelledby="dsl-heading">
      <div class="section-heading">
        <div>
          <h2 id="dsl-heading">Live Pipe / CQL DSL Workbench</h2>
          <p>Run Pipe or CQL queries with token budgets, counterfactual source exclusions, and inline score breakdowns.</p>
        </div>
      </div>
      <div class="tool">
        <div class="search-row">
          <label>Namespace<input bind:value={dslNamespace} autocomplete="off" /></label>
          <label>Max Tokens<input bind:value={dslMaxTokens} inputmode="numeric" autocomplete="off" /></label>
          <label>Counterfactual Exclude Sources (CSV)<input bind:value={dslExcludeSources} placeholder="untrusted-bot, scraper-2" autocomplete="off" /></label>
        </div>
        <div class="inspect-row">
          <label style="flex:1">DSL Query<input bind:value={dslQuery} placeholder='search "TLS" | top 10' autocomplete="off" /></label>
          <button type="button" onclick={runDSLWorkbench}>Execute DSL</button>
        </div>
        {#if dslMessage}<p class="muted">{dslMessage}</p>{/if}
        {#if dslResponse && Array.isArray(dslResponse.results)}
          <div class="results">
            {#each dslResponse.results as item}
              <article class="result dsl-result">
                <div>
                  <strong>{item.text || item.id}</strong>
                  <span>{item.source_id || 'unknown'} · score {Number(item.score || 0).toFixed(3)} · {item.retrieval_source || 'hybrid'}</span>
                  <div class="breakdown-bar" title="Score breakdown">
                    {#each scoreBreakdownSegments(item.score_breakdown) as seg}
                      {#if seg.pct > 0}
                        <span class={`seg-${seg.key}`} style={`width:${seg.pct}%`}>{seg.key.slice(0, 3)} {seg.pct}%</span>
                      {/if}
                    {/each}
                  </div>
                </div>
              </article>
            {/each}
          </div>
        {/if}
      </div>
    </section>
  {/if}

  {#if activeTab === 'operations'}
    <section class="operations" aria-labelledby="ops-heading">
      <div class="section-heading">
        <div>
          <h2 id="ops-heading">Operator Workflows</h2>
          <p>Review queue decisions, source quarantine triage, acquisition approvals, recovery reconciliation, and time travel.</p>
        </div>
        <div class="search-row">
          <label>Namespace<input bind:value={opsNamespace} autocomplete="off" /></label>
          <label>Status<input bind:value={reviewStatusFilter} placeholder="open / assigned" autocomplete="off" /></label>
          <label>Owner<input bind:value={reviewOwnerFilter} placeholder="alice" autocomplete="off" /></label>
          <label>Source<input bind:value={reviewSourceFilter} placeholder="source-id" autocomplete="off" /></label>
          <button type="button" onclick={refreshOperations}>Refresh</button>
          <button type="button" class="ghost" onclick={() => toggleLiveEvents(opsNamespace)}>{liveStreamConnected ? 'Stop SSE' : 'Live SSE'}</button>
        </div>
      </div>
      {#if opsMessage}<p class="muted">{opsMessage}</p>{/if}

      <section class="panel" style="margin-bottom: 1rem;">
        <div class="panel-title">
          <h3>Live Event Stream ({liveEvents.length})</h3>
          <span class="muted">{liveStreamStatus}</span>
        </div>
        {#if liveEvents.length === 0}
          <p class="muted">Click Live SSE to subscribe to real-time belief, feedback, and branch events.</p>
        {:else}
          {#each liveEvents.slice(0, 8) as ev}
            <article class="result">
              <div><strong>{ev.type}</strong><span>{ev.namespace} · {formatDate(String(ev.tx_time || ''))} · {shortID(String(ev.id || ''))}</span></div>
            </article>
          {/each}
        {/if}
      </section>

      <section class="panel" style="margin-bottom: 1rem;">
        <div class="panel-title">
          <h3>Source Quarantine Triage</h3>
          <div class="result-actions">
            <label>Min Refutations<input bind:value={quarantineMinRefutations} style="width:4rem" inputmode="numeric" /></label>
            <label>Max Cred<input bind:value={quarantineMaxCredibility} style="width:4.5rem" /></label>
            <button type="button" class="ghost" onclick={() => runQuarantine(false)}>Dry-Run Preview</button>
            <button type="button" onclick={() => runQuarantine(true)}>Execute Quarantine</button>
          </div>
        </div>
        {#if quarantineMessage}<p class="muted">{quarantineMessage}</p>{/if}
        {#if quarantinePlan && Array.isArray(quarantinePlan.candidates) && quarantinePlan.candidates.length > 0}
          {#each quarantinePlan.candidates as cand}
            <article class="result">
              <div>
                <strong>{cand.source_id}</strong>
                <span>credibility {Number(cand.effective_credibility || 0).toFixed(2)} · refuted {cand.refuted_count || 0} · {cand.applied || cand.already_quarantined ? 'quarantined' : 'candidate'}</span>
              </div>
              <button type="button" class="ghost" onclick={() => rollbackQuarantine(String(cand.source_id))}>Rollback</button>
            </article>
          {/each}
        {/if}
      </section>

      <div class="ranking-grid">
        <section class="panel">
          <h3>Review Queue ({reviewItems.length})</h3>
          {#if reviewItems.length === 0}
            <p class="muted">No open review items.</p>
          {:else}
            {#each reviewItems as item}
              <article class="result">
                <div><strong>{item.type} · {item.review_id}</strong><span>priority {Number(item.priority || 0).toFixed(2)} · {item.reason || item.suggested || ''}</span></div>
                <div class="result-actions">
                  <button type="button" class="ghost" onclick={() => resolveReviewItem(String(item.review_id), 'resolved')}>Resolve</button>
                  <button type="button" class="ghost" onclick={() => resolveReviewItem(String(item.review_id), 'snoozed')}>Snooze</button>
                </div>
              </article>
            {/each}
          {/if}
        </section>

        <section class="panel">
          <h3>Acquisition Candidates ({acqCandidates.length})</h3>
          {#if acqCandidates.length === 0}
            <p class="muted">No pending acquisition candidates.</p>
          {:else}
            {#each acqCandidates as cand}
              <article class="result">
                <div><strong>{cand.content || cand.candidate_id}</strong><span>source {cand.source_id || 'unknown'}</span></div>
                <div class="result-actions">
                  <button type="button" class="ghost" onclick={() => decideCandidate(String(cand.candidate_id), 'approve')}>Approve</button>
                  <button type="button" class="ghost" onclick={() => decideCandidate(String(cand.candidate_id), 'reject')}>Reject</button>
                </div>
              </article>
            {/each}
          {/if}
        </section>
      </div>

      <div class="ranking-grid">
        <section class="panel">
          <div class="panel-title">
            <h3>Recovery Backlog ({pendingWrites.length})</h3>
            <button type="button" class="ghost" onclick={reconcileRecovery}>Reconcile</button>
          </div>
          {#if pendingWrites.length === 0}
            <p class="muted">No pending recovery write intents.</p>
          {:else}
            <pre>{JSON.stringify(pendingWrites, null, 2)}</pre>
          {/if}
        </section>

        <section class="panel">
          <h3>Time Travel Snapshot</h3>
          <div class="search-row">
            <label>As Of (RFC3339)<input bind:value={timeTravelAsOf} autocomplete="off" /></label>
            <button type="button" onclick={runTimeTravel}>Query</button>
          </div>
          {#if timeTravelOutput}<pre>{timeTravelOutput}</pre>{/if}
        </section>
      </div>
    </section>
  {/if}

  {#if activeTab === 'keys'}
    <section class="operations" aria-labelledby="keys-heading">
      <div class="section-heading">
        <div>
          <h2 id="keys-heading">API Key Management</h2>
          <p>Issue rotatable, tenant-scoped bearer keys and revoke compromised credentials immediately.</p>
        </div>
        <button type="button" class="ghost" onclick={refreshAPIKeys}>Refresh Keys</button>
      </div>
      {#if apiKeyMessage}<p class="muted">{apiKeyMessage}</p>{/if}
      {#if createdRawKey}
        <section class="panel" style="margin-bottom: 1rem;">
          <strong>One-Time API Secret (save now):</strong>
          <pre>{createdRawKey}</pre>
        </section>
      {/if}
      <section class="panel" style="margin-bottom: 1rem;">
        <h3>Issue New API Key</h3>
        <div class="search-row">
          <label>Tenant<input bind:value={newKeyTenant} autocomplete="off" /></label>
          <label>Name<input bind:value={newKeyName} placeholder="ci-agent" autocomplete="off" /></label>
          <label>TTL (seconds)<input bind:value={newKeyTTL} inputmode="numeric" autocomplete="off" /></label>
        </div>
        <div class="search-row" style="margin-top: 0.5rem;">
          <label><input type="checkbox" bind:checked={newKeyPermRead} /> read</label>
          <label><input type="checkbox" bind:checked={newKeyPermWrite} /> write</label>
          <label><input type="checkbox" bind:checked={newKeyPermAdmin} /> admin</label>
          <button type="button" onclick={createAPIKey}>Create API Key</button>
        </div>
      </section>
      <section class="panel">
        <h3>Issued Keys ({apiKeys.length})</h3>
        {#if apiKeys.length === 0}
          <p class="muted">No dynamic API keys issued yet.</p>
        {:else}
          {#each apiKeys as key}
            <article class="result">
              <div>
                <strong>{key.name || key.prefix} ({key.prefix})</strong>
                <span>tenant {key.tenant} · perms {Array.isArray(key.permissions) ? key.permissions.join(', ') : ''} · {key.revoked_at ? `revoked ${formatDate(String(key.revoked_at))}` : 'active'}</span>
              </div>
              {#if !key.revoked_at}
                <button type="button" class="ghost" onclick={() => revokeAPIKey(String(key.id))}>Revoke</button>
              {/if}
            </article>
          {/each}
        {/if}
      </section>
    </section>
  {/if}

  {#if activeTab === 'debugger'}
    <section class="debugger" aria-labelledby="debugger-heading">
      <div class="section-heading">
        <div>
          <h2 id="debugger-heading">Belief Debugger</h2>
          <p>Search claims, inspect epistemic evidence, and follow source trust or contradiction paths.</p>
        </div>
      </div>
      <div class="tool">
        <div class="search-row">
          <label>Namespace<input bind:value={searchNamespace} autocomplete="off" /></label>
          <label>Search<input bind:value={searchQuery} placeholder="text, source, label, or UUID" autocomplete="off" /></label>
          <label>Limit<input bind:value={searchLimit} inputmode="numeric" autocomplete="off" /></label>
          <button type="button" onclick={runSearch}>Search</button>
        </div>
        {#if searchMessage || searchResults.length > 0}
          <div class="results">
            {#if searchMessage}<p>{searchMessage}</p>{/if}
            {#each searchResults as result}
              <article class="result">
                <div><strong>{result.text || result.id}</strong><span>{result.id} | {result.source_id || 'unknown source'} | confidence {(result.confidence || 0).toFixed(2)} | {result.match_reason}</span></div>
                <div class="result-actions"><button type="button" class="ghost" onclick={() => inspectResult(result)}>Inspect</button><button type="button" class="ghost" onclick={() => addCompareTarget(result)}>Compare</button></div>
              </article>
            {/each}
          </div>
        {/if}
        <div class="inspect-row">
          <label>Namespace<input bind:value={debugNamespace} autocomplete="off" /></label>
          <label>Node ID<input bind:value={debugID} placeholder="00000000-0000-0000-0000-000000000000" autocomplete="off" /></label>
          <button type="button" onclick={inspectNode}>Inspect</button>
        </div>

        {#if debugAudit?.epistemics}
          <div class="epistemics-workbench">
            <section class="panel evidence-claim">
              <div>
                <span class="eyebrow">Selected claim</span>
                <h3>{debugAudit.epistemics.text || debugAudit.epistemics.node_id}</h3>
                <p>{debugAudit.epistemics.namespace} · {shortID(debugAudit.epistemics.node_id)}</p>
              </div>
              <div class="evidence-score">
                <span>Confidence</span>
                <strong>{score(debugAudit.Node?.Confidence || 0)}</strong>
                <small>v{debugAudit.Node?.Version || 0}</small>
                {#if !debugEvaluationID}
                  <div class="result-actions">
                    <button type="button" class="ghost" onclick={() => sendClaimFeedback('validate')}>Validate</button>
                    <button type="button" class="ghost" onclick={() => sendClaimFeedback('refute')}>Refute</button>
                    <button type="button" class="ghost" onclick={() => sendClaimFeedback('useful')}>Useful</button>
                    <button type="button" class="ghost" onclick={() => sendClaimFeedback('stale')}>Stale</button>
                  </div>
                {/if}
                {#if feedbackMessage}<small>{feedbackMessage}</small>{/if}
              </div>
            </section>

            <section class="evidence-metrics">
              <article><span>Support</span><strong>{debugAudit.epistemics.counts.supporters}</strong><small>incoming evidence</small></article>
              <article><span>Contradictions</span><strong>{debugAudit.epistemics.counts.contradictors}</strong><small>conflict paths</small></article>
              <article><span>Provenance</span><strong>{debugAudit.epistemics.counts.provenance}</strong><small>derived chain</small></article>
              <article><span>Neighbors</span><strong>{debugAudit.epistemics.counts.graph_neighbors}</strong><small>graph context</small></article>
            </section>

            <div class="epistemics-grid">
              <section class="panel source-panel">
                <div class="panel-title">
                  <h3>Source Context</h3>
                  <span>{credibilityLabel(debugAudit.epistemics.source.effective_credibility)}</span>
                </div>
                <strong>{debugAudit.epistemics.source.external_id || 'unknown source'}</strong>
                <div class="source-score">
                  <span>Credibility</span>
                  <strong>{score(debugAudit.epistemics.source.effective_credibility)}</strong>
                  <div class="bar-track"><span style={`width:${width(debugAudit.epistemics.source.effective_credibility)}`}></span></div>
                </div>
                <dl>
                  <div><dt>Beta</dt><dd>{score(debugAudit.epistemics.source.alpha || 0)} / {score(debugAudit.epistemics.source.beta || 0)}</dd></div>
                  <div><dt>Variance</dt><dd>{score(debugAudit.epistemics.source.credibility_variance)}</dd></div>
                  <div><dt>Validated</dt><dd>{debugAudit.epistemics.source.claims_validated || 0}</dd></div>
                  <div><dt>Refuted</dt><dd>{debugAudit.epistemics.source.claims_refuted || 0}</dd></div>
                </dl>
                <div class="chip-row">
                  {#each debugAudit.epistemics.source.labels || ['unlabeled'] as label}
                    <span>{label}</span>
                  {/each}
                </div>
              </section>

              <section class="panel timeline-panel">
                <div class="panel-title">
                  <h3>Source Trust Timeline</h3>
                  <span>{debugAudit.epistemics.counts.source_trust_points} points</span>
                </div>
                {#if debugAudit.epistemics.source_trust_timeline.length > 0}
                  <div class="timeline-rail">
                    {#each debugAudit.epistemics.source_trust_timeline as point, index}
                      <button type="button" class="timeline-point" title={timelineTitle(point)} style={`left:${timelineLeft(index, debugAudit.epistemics.source_trust_timeline.length)}; bottom:${Math.max(8, timelineValue(point) * 82)}%`}>
                        <span>{score(timelineValue(point))}</span>
                      </button>
                    {/each}
                  </div>
                  <div class="timeline-events">
                    {#each debugAudit.epistemics.source_trust_timeline.slice(-4) as point}
                      <div><strong>{point.action}</strong><span>{score(timelineValue(point))} · {formatDate(point.time)}</span></div>
                    {/each}
                  </div>
                {:else}
                  <p class="muted">No source feedback events yet. Validate or refute claims from this source to build a trust trace.</p>
                {/if}
              </section>

              <section class="panel timeline-panel">
                <div class="panel-title">
                  <h3>Confidence History</h3>
                  <span>{debugAudit.epistemics.counts.confidence_versions} versions</span>
                </div>
                {#if debugAudit.epistemics.confidence_timeline.length > 0}
                  <div class="timeline-rail confidence">
                    {#each debugAudit.epistemics.confidence_timeline as point, index}
                      <button type="button" class="timeline-point" title={timelineTitle(point)} style={`left:${timelineLeft(index, debugAudit.epistemics.confidence_timeline.length)}; bottom:${Math.max(8, timelineValue(point) * 82)}%`}>
                        <span>v{point.version}</span>
                      </button>
                    {/each}
                  </div>
                {:else}
                  <p class="muted">No version history is available for this node.</p>
                {/if}
              </section>
            </div>

            <div class="epistemics-main">
              <section class="panel contradiction-panel">
                <div class="panel-title">
                  <h3>Contradiction Paths</h3>
                  <span>{debugAudit.epistemics.contradiction_paths.length} paths</span>
                </div>
                {#if debugAudit.epistemics.contradiction_paths.length > 0}
                  {#each debugAudit.epistemics.contradiction_paths as path}
                    <article class="path-row">
                      <div>
                        <span class={`severity ${path.severity}`}>{path.severity}</span>
                        <strong>{path.relation}</strong>
                        <p>{path.other_text || path.other_node_id}</p>
                        <small>{shortID(path.claim_id)} -> {path.edge_weight ? score(path.edge_weight) : '1.000'} -> {shortID(path.other_node_id)} · gap {score(path.confidence_gap)}</small>
                      </div>
                      <button type="button" class="ghost" onclick={() => compareContradiction(path)}>Compare</button>
                    </article>
                  {/each}
                {:else}
                  <p class="muted">No contradiction edges were found for this claim.</p>
                {/if}
              </section>

              <section class="panel graph-panel">
                <div class="panel-title">
                  <h3>Graph & Source Context</h3>
                  <span>{debugAudit.epistemics.graph_context.length} neighbors</span>
                </div>
                {#if debugAudit.epistemics.graph_context.length > 0}
                  <div class="graph-list">
                    {#each debugAudit.epistemics.graph_context as node}
                      <button type="button" class="graph-row" onclick={() => inspectGraphNode(node)}>
                        <span class="relation">{node.relation}</span>
                        <strong>{node.text || node.node_id}</strong>
                        <small>{shortID(node.node_id)} · {node.source_id || 'unknown source'} · confidence {score(node.confidence)}</small>
                      </button>
                    {/each}
                  </div>
                {:else}
                  <p class="muted">No active graph neighbors were found.</p>
                {/if}
              </section>
            </div>
          </div>
        {/if}

        <details class="raw-audit">
          <summary>Raw audit JSON</summary>
          <pre>{debugOutput}</pre>
        </details>
      </div>
    </section>
  {/if}

  {#if activeTab === 'compare'}
    <section class="compare" aria-labelledby="compare-heading">
      <h2 id="compare-heading">Explain Rank Compare</h2>
      <div class="tool">
        <div class="compare-row">
          <label>Left node<input bind:value={compareLeft} placeholder="Node UUID" autocomplete="off" /></label>
          <label>Right node<input bind:value={compareRight} placeholder="Node UUID" autocomplete="off" /></label>
          <label>Query text<input bind:value={compareQuery} placeholder="optional query context" autocomplete="off" /></label>
          <button type="button" onclick={compareRank}>Compare</button>
        </div>
        {#if compareSummary}<p class="compare-summary">{compareSummary}</p>{/if}
        <pre>{compareOutput}</pre>
      </div>
    </section>
  {/if}

  <section class="links" aria-labelledby="links-heading">
    <h2 id="links-heading">Quick Links</h2>
    <a href="/healthz">Liveness (/healthz)</a>
    <a href="/readyz">Readiness (/readyz)</a>
    <a href="/metrics">Prometheus Metrics</a>
    <a href="/debug/pprof/">Profiling</a>
    <a href="/debug/vars">expvar</a>
  </section>
</main>
