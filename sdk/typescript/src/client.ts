import type {
  Provenance,
  BranchPromoteOptions,
  ViewLayer,
  ViewRetrieveRequest,
  GovernancePolicy,
  CreateAPIKeyRequest,
  WriteRequest,
  WriteResult,
  RetrieveRequest,
  BudgetedRetrieveResult,
  Result,
  IngestResult,
  FeedbackResult,
  ExplainRankRequest,
  ReviewDecisionRequest,
  GDPREraseRequest,
  AcquisitionExecutionPlan,
  AcquisitionExecutionRequest,
  AcquisitionReviewCandidate,
  ReviewWorkerRequest,
} from './types.js';

export type TokenProvider = () => string | Promise<string>;

/** Top-level client for a contextdb server. */
export class ContextDB {
  private baseUrl: string;
  private token: string;
  private tokenProvider?: TokenProvider;

  constructor(baseUrl: string, options: { token?: string; tokenProvider?: TokenProvider } = {}) {
    this.baseUrl = baseUrl.replace(/\/$/, '');
    this.token = options.token ?? '';
    this.tokenProvider = options.tokenProvider;
  }

  /** Return a namespace handle. */
  namespace(name: string, mode: string = 'general'): Namespace {
    return new Namespace(this.baseUrl, name, mode, this.token, this.tokenProvider);
  }

  private async fetch(input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> {
    const headers = new Headers(init.headers);
    const activeToken = this.tokenProvider ? await this.tokenProvider() : this.token;
    if (activeToken) headers.set('Authorization', `Bearer ${activeToken}`);
    return globalThis.fetch(input, { ...init, headers });
  }

  /** Health check. */
  async ping(): Promise<{ status: string }> {
    const resp = await this.fetch(`${this.baseUrl}/v1/ping`);
    if (!resp.ok) throw new Error(`ping failed: ${resp.status}`);
    return resp.json();
  }

  /** Get server stats. */
  async stats(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(`${this.baseUrl}/v1/stats`);
    if (!resp.ok) throw new Error(`stats failed: ${resp.status}`);
    return resp.json();
  }

  /** Get server version, features, and schema migration metadata. */
  async version(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(`${this.baseUrl}/v1/version`);
    if (!resp.ok) throw new Error(`version failed: ${resp.status}`);
    return resp.json();
  }

  /** Get configured storage backend details. */
  async backends(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(`${this.baseUrl}/v1/backends`);
    if (!resp.ok) throw new Error(`backends failed: ${resp.status}`);
    return resp.json();
  }

  /** Create a dynamic tenant-scoped API key. */
  async createAPIKey(req: CreateAPIKeyRequest): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = { tenant: req.tenant };
    if (req.name) body.name = req.name;
    if (req.permissions?.length) body.permissions = req.permissions;
    if (req.ttlSeconds) body.ttl_seconds = req.ttlSeconds;
    if (req.expiresAt) body.expires_at = req.expiresAt;
    const resp = await this.fetch(`${this.baseUrl}/v1/admin/keys`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`createAPIKey failed: ${resp.status}`);
    return resp.json();
  }

  /** List redacted API keys visible to the authenticated tenant. */
  async listAPIKeys(): Promise<Record<string, unknown>[]> {
    const resp = await this.fetch(`${this.baseUrl}/v1/admin/keys`);
    if (!resp.ok) throw new Error(`listAPIKeys failed: ${resp.status}`);
    const data = await resp.json();
    return data.keys ?? [];
  }

  /** Revoke an API key by ID. */
  async revokeAPIKey(keyId: string): Promise<Record<string, unknown>> {
    const resp = await this.fetch(`${this.baseUrl}/v1/admin/keys/${encodeURIComponent(keyId)}/revoke`, {
      method: 'POST',
    });
    if (!resp.ok) throw new Error(`revokeAPIKey failed: ${resp.status}`);
    return resp.json();
  }

  /** Fetch Ed25519 JWKS public keys for verifying GDPR erasure certificates. */
  async gdprPublicKeys(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(`${this.baseUrl}/v1/gdpr/public-keys`);
    if (!resp.ok) throw new Error(`gdprPublicKeys failed: ${resp.status}`);
    return resp.json();
  }

  /** Verify a signed GDPR erasure certificate (returns payload on 200 or 409). */
  async verifyGDPRCertificate(certificate: Record<string, unknown>): Promise<Record<string, unknown>> {
    const resp = await this.fetch(`${this.baseUrl}/v1/gdpr/certificates/verify`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(certificate),
    });
    if (!resp.ok && resp.status !== 409) throw new Error(`verifyGDPRCertificate failed: ${resp.status}`);
    return resp.json();
  }

  /** Trigger online KMS DEK rotation for a tenant. */
  async rotateKMSDEK(opts: { tenant?: string; namespaces?: string[] } = {}): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = {};
    if (opts.tenant) body.tenant = opts.tenant;
    if (opts.namespaces?.length) body.namespaces = opts.namespaces;
    const resp = await this.fetch(`${this.baseUrl}/v1/admin/kms/rotate`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`rotateKMSDEK failed: ${resp.status}`);
    return resp.json();
  }

  /** Retrieve ranked claims across multiple namespaces using weighted layers. */
  async retrieveView(req: ViewRetrieveRequest): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = {
      layers: req.layers.map((l: ViewLayer) => ({
        namespace: l.namespace,
        ...(l.weight !== undefined ? { weight: l.weight } : {}),
        ...(l.mode ? { mode: l.mode } : {}),
      })),
      top_k: req.topK ?? 10,
    };
    if (req.text) body.text = req.text;
    if (req.vector) body.vector = req.vector;
    if (req.labels) body.labels = req.labels;
    if (req.maxTokens) body.max_tokens = req.maxTokens;
    const resp = await this.fetch(`${this.baseUrl}/v1/views/retrieve`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`retrieveView failed: ${resp.status}`);
    return resp.json();
  }
}

function mapResult(r: Record<string, unknown>): Result {
  const bd = (r.score_breakdown as Record<string, unknown>) ?? {};
  return {
    id: (r.id as string) ?? '',
    namespace: (r.namespace as string) ?? '',
    labels: (r.labels as string[]) ?? [],
    properties: (r.properties as Record<string, unknown>) ?? {},
    score: (r.score as number) ?? 0,
    similarityScore: (r.similarity_score as number) ?? 0,
    confidenceScore: (r.confidence_score as number) ?? 0,
    recencyScore: (r.recency_score as number) ?? 0,
    utilityScore: (r.utility_score as number) ?? 0,
    scoreBreakdown: {
      similarity: (bd.similarity as number) ?? 0,
      confidence: (bd.confidence as number) ?? 0,
      recency: (bd.recency as number) ?? 0,
      utility: (bd.utility as number) ?? 0,
    },
    retrievalSource: (r.retrieval_source as string) ?? '',
  };
}

function mapFeedback(data: Record<string, unknown>): FeedbackResult {
  return {
    nodeId: (data.node_id as string) ?? '',
    action: (data.action as string) ?? '',
    confidence: (data.confidence as number) ?? 0,
    utility: (data.utility as number) ?? 0,
    sourceId: data.source_id as string | undefined,
    sourceCredibility: data.source_credibility as number | undefined,
    reason: data.reason as string | undefined,
  };
}

/** A namespace-scoped handle for reads and writes. */
export class Namespace {
  private baseUrl: string;
  private name: string;
  private mode: string;
  private token: string;
  private tokenProvider?: TokenProvider;

  constructor(baseUrl: string, name: string, mode: string, token = '', tokenProvider?: TokenProvider) {
    this.baseUrl = baseUrl;
    this.name = name;
    this.mode = mode;
    this.token = token;
    this.tokenProvider = tokenProvider;
  }

  private nsUrl(suffix: string): string {
    return `${this.baseUrl}/v1/namespaces/${encodeURIComponent(this.name)}${suffix}`;
  }

  private async fetch(input: RequestInfo | URL, init: RequestInit = {}): Promise<Response> {
    const headers = new Headers(init.headers);
    const activeToken = this.tokenProvider ? await this.tokenProvider() : this.token;
    if (activeToken) headers.set('Authorization', `Bearer ${activeToken}`);
    return globalThis.fetch(input, { ...init, headers });
  }

  /** Write a node to this namespace. */
  async write(req: WriteRequest): Promise<WriteResult> {
    const body: Record<string, unknown> = {
      mode: this.mode,
      content: req.content ?? '',
      source_id: req.sourceId ?? '',
    };
    if (req.labels) body.labels = req.labels;
    if (req.properties) body.properties = req.properties;
    if (req.vector) body.vector = req.vector;
    if (req.modelId) body.model_id = req.modelId;
    if (req.confidence) body.confidence = req.confidence;
    if (req.validFrom) body.valid_from = req.validFrom;
    if (req.memType) body.mem_type = req.memType;
    if (req.dedup) body.dedup = req.dedup;
    if (req.skipDedup) body.skip_dedup = req.skipDedup;
    if (req.provenance) body.provenance = req.provenance;

    const resp = await this.fetch(this.nsUrl('/write'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`write failed: ${resp.status}`);
    const data = await resp.json();

    return {
      nodeId: data.node_id ?? '',
      admitted: data.admitted ?? false,
      reason: data.reason,
      conflictIds: data.conflict_ids,
    };
  }

  /** Fetch one node by ID. */
  async getNode(nodeId: string): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}`));
    if (!resp.ok) throw new Error(`getNode failed: ${resp.status}`);
    return resp.json();
  }

  /** Retract one source's assertion while preserving independent support. */
  async retractSourceAssertion(nodeId: string, sourceId: string, reason = '', effectiveAt?: string): Promise<void> {
    const response = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}/retract-source`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ source_id: sourceId, reason, ...(effectiveAt ? { effective_at: effectiveAt } : {}) }),
    });
    if (!response.ok) throw new Error(`retractSourceAssertion failed: ${response.status}`);
  }

  private buildRetrieveBody(req: RetrieveRequest): Record<string, unknown> {
    const body: Record<string, unknown> = {
      top_k: req.topK ?? 10,
    };
    if (req.vector) body.vector = req.vector;
    if (req.vectors) body.vectors = req.vectors;
    if (req.text) body.text = req.text;
    if (req.candidateK) body.candidate_k = req.candidateK;
    if (req.rerankK) body.rerank_k = req.rerankK;
    if (req.seedIds) body.seed_ids = req.seedIds;
    if (req.labels) body.labels = req.labels;
    if (req.asOf) body.as_of = req.asOf;
    if (req.validAt) body.valid_at = req.validAt;
    if (req.knownAt) body.known_at = req.knownAt;
    if (req.includeSourceIds) body.include_source_ids = req.includeSourceIds;
    if (req.excludeSourceIds) body.exclude_source_ids = req.excludeSourceIds;
    if (req.maxTokens) body.max_tokens = req.maxTokens;
    if (req.scoreParams) {
      body.score_params = {
        similarity_weight: req.scoreParams.similarityWeight ?? 0,
        confidence_weight: req.scoreParams.confidenceWeight ?? 0,
        recency_weight: req.scoreParams.recencyWeight ?? 0,
        utility_weight: req.scoreParams.utilityWeight ?? 0,
        decay_alpha: req.scoreParams.decayAlpha ?? 0,
      };
    }
    return body;
  }

  /** Retrieve nodes from this namespace. */
  async retrieve(req: RetrieveRequest): Promise<Result[]> {
    const resp = await this.fetch(this.nsUrl('/retrieve'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(this.buildRetrieveBody(req)),
    });
    if (!resp.ok) throw new Error(`retrieve failed: ${resp.status}`);
    const data = await resp.json();
    return (data.results ?? []).map(mapResult);
  }

  /** Retrieve nodes packed into a token budget with envelope metadata. */
  async retrieveBudgeted(req: RetrieveRequest): Promise<BudgetedRetrieveResult> {
    const resp = await this.fetch(this.nsUrl('/retrieve'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(this.buildRetrieveBody(req)),
    });
    if (!resp.ok) throw new Error(`retrieveBudgeted failed: ${resp.status}`);
    const data = await resp.json();
    return {
      results: (data.results ?? []).map(mapResult),
      tokenBudget: data.token_budget ?? req.maxTokens ?? 0,
      tokensUsed: data.tokens_used ?? 0,
      countingMethod: data.counting_method ?? '',
      omittedCount: data.omitted_count ?? 0,
      truncated: Boolean(data.truncated),
    };
  }

  /** Execute a Pipe or CQL query string via the DSL endpoint. */
  async queryDSL(query: string, vector?: number[]): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = { mode: this.mode, query };
    if (vector) body.vector = vector;
    const resp = await this.fetch(this.nsUrl('/query'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`queryDSL failed: ${resp.status}`);
    return resp.json();
  }

  /** Return narrative explanation for a node. */
  async explain(nodeId: string): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}/narrative`));
    if (!resp.ok) throw new Error(`explain failed: ${resp.status}`);
    return resp.json();
  }

  /** Compare ranking factors between two nodes. */
  async explainRank(req: ExplainRankRequest): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = {
      mode: this.mode,
      node_id: req.nodeId,
      other_node_id: req.otherNodeId,
    };
    if (req.text) body.text = req.text;
    if (req.vector) body.vector = req.vector;
    if (req.asOf) body.as_of = req.asOf;
    if (req.maxDepth) body.max_depth = req.maxDepth;
    if (req.scoreParams) {
      body.score_params = {
        similarity_weight: req.scoreParams.similarityWeight ?? 0,
        confidence_weight: req.scoreParams.confidenceWeight ?? 0,
        recency_weight: req.scoreParams.recencyWeight ?? 0,
        utility_weight: req.scoreParams.utilityWeight ?? 0,
        decay_alpha: req.scoreParams.decayAlpha ?? 0,
      };
    }
    const resp = await this.fetch(this.nsUrl('/rank/explain'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`explainRank failed: ${resp.status}`);
    return resp.json();
  }

  /** Validate a claim, increasing confidence and source credibility. */
  async validateClaim(nodeId: string): Promise<FeedbackResult> {
    const resp = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}/validate`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: this.mode }),
    });
    if (!resp.ok) throw new Error(`validateClaim failed: ${resp.status}`);
    return mapFeedback(await resp.json());
  }

  /** Refute a claim with a reason. */
  async refuteClaim(nodeId: string, reason = ''): Promise<FeedbackResult> {
    const resp = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}/refute`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: this.mode, reason }),
    });
    if (!resp.ok) throw new Error(`refuteClaim failed: ${resp.status}`);
    return mapFeedback(await resp.json());
  }

  /** Mark a node as useful (SM-2 quality 1-5). */
  async markUseful(nodeId: string, quality = 4): Promise<FeedbackResult> {
    const resp = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}/useful`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: this.mode, quality }),
    });
    if (!resp.ok) throw new Error(`markUseful failed: ${resp.status}`);
    return mapFeedback(await resp.json());
  }

  /** Mark a node as stale. */
  async markStale(nodeId: string, reason = ''): Promise<FeedbackResult> {
    const resp = await this.fetch(this.nsUrl(`/nodes/${encodeURIComponent(nodeId)}/stale`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: this.mode, reason }),
    });
    if (!resp.ok) throw new Error(`markStale failed: ${resp.status}`);
    return mapFeedback(await resp.json());
  }

  /** Fetch durable feedback events in this namespace. */
  async feedbackEvents(after?: string): Promise<Record<string, unknown>[]> {
    const params = new URLSearchParams();
    if (after) params.set('after', after);
    const qs = params.toString() ? `?${params.toString()}` : '';
    const resp = await this.fetch(this.nsUrl(`/feedback/events${qs}`));
    if (!resp.ok) throw new Error(`feedbackEvents failed: ${resp.status}`);
    const data = await resp.json();
    return data.events ?? [];
  }

  /** Fetch source credibility timeline points. */
  async sourceTrustTimeline(sourceId: string, after?: string): Promise<Record<string, unknown>[]> {
    const params = new URLSearchParams();
    if (after) params.set('after', after);
    const qs = params.toString() ? `?${params.toString()}` : '';
    const resp = await this.fetch(this.nsUrl(`/sources/${encodeURIComponent(sourceId)}/trust${qs}`));
    if (!resp.ok) throw new Error(`sourceTrustTimeline failed: ${resp.status}`);
    const data = await resp.json();
    return data.points ?? [];
  }

  /** Detect knowledge gaps in this namespace. */
  async knowledgeGaps(opts: { topK?: number; minGapSize?: number; maxGaps?: number } = {}): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/gaps'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        mode: this.mode,
        ...(opts.topK ? { top_k: opts.topK } : {}),
        ...(opts.minGapSize ? { min_gap_size: opts.minGapSize } : {}),
        ...(opts.maxGaps ? { max_gaps: opts.maxGaps } : {}),
      }),
    });
    if (!resp.ok) throw new Error(`knowledgeGaps failed: ${resp.status}`);
    return resp.json();
  }

  /** Build a prioritized knowledge acquisition plan. */
  async acquisitionPlan(opts: { topK?: number; minGapSize?: number; maxGaps?: number; budget?: number } = {}): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/acquisition/plan'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        mode: this.mode,
        ...(opts.topK ? { top_k: opts.topK } : {}),
        ...(opts.minGapSize ? { min_gap_size: opts.minGapSize } : {}),
        ...(opts.maxGaps ? { max_gaps: opts.maxGaps } : {}),
        ...(opts.budget ? { budget: opts.budget } : {}),
      }),
    });
    if (!resp.ok) throw new Error(`acquisitionPlan failed: ${resp.status}`);
    return resp.json();
  }

  /** Fetch review queue items. */
  async reviewQueue(opts: { status?: string; owner?: string; sourceId?: string; limit?: number } = {}): Promise<Record<string, unknown>[]> {
    const params = new URLSearchParams();
    if (opts.status) params.set('status', opts.status);
    if (opts.owner) params.set('owner', opts.owner);
    if (opts.sourceId) params.set('source_id', opts.sourceId);
    if (opts.limit) params.set('limit', String(opts.limit));
    const qs = params.toString() ? `?${params.toString()}` : '';
    const resp = await this.fetch(this.nsUrl(`/review/queue${qs}`));
    if (!resp.ok) throw new Error(`reviewQueue failed: ${resp.status}`);
    const data = await resp.json();
    return data.items ?? [];
  }

  /** Record a review workflow decision. */
  async recordReviewDecision(req: ReviewDecisionRequest): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/review/decisions'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        mode: this.mode,
        review_id: req.reviewId,
        status: req.status,
        ...(req.owner ? { owner: req.owner } : {}),
        ...(req.decision ? { decision: req.decision } : {}),
        ...(req.note ? { note: req.note } : {}),
        ...(req.recheckAt ? { recheck_at: req.recheckAt } : {}),
      }),
    });
    if (!resp.ok) throw new Error(`recordReviewDecision failed: ${resp.status}`);
    return resp.json();
  }

  /** List pending recovery write intents. */
  async pendingWrites(): Promise<Record<string, unknown>[]> {
    const resp = await this.fetch(this.nsUrl('/recovery/pending'));
    if (!resp.ok) throw new Error(`pendingWrites failed: ${resp.status}`);
    const data = await resp.json();
    return data.pending ?? [];
  }

  /** Reconcile pending recovery write intents. */
  async reconcileRecovery(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/recovery/reconcile'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({}),
    });
    if (!resp.ok) throw new Error(`reconcileRecovery failed: ${resp.status}`);
    return resp.json();
  }

  /** Compute belief diff across active claims in this namespace. */
  async beliefDiff(nodeIds?: string[]): Promise<Record<string, unknown>> {
    const params = new URLSearchParams();
    if (nodeIds && nodeIds.length > 0) params.set('node_ids', nodeIds.join(','));
    const qs = params.toString() ? `?${params.toString()}` : '';
    const resp = await this.fetch(this.nsUrl(`/belief-diff${qs}`));
    if (!resp.ok) throw new Error(`beliefDiff failed: ${resp.status}`);
    return resp.json();
  }

  /** Execute GDPR erasure for a source, entity, or node list. */
  async gdprErase(req: GDPREraseRequest): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/gdpr/erase'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ...(req.sourceId ? { source_id: req.sourceId } : {}),
        ...(req.entityName ? { entity_name: req.entityName } : {}),
        ...(req.nodeIds ? { node_ids: req.nodeIds } : {}),
        ...(req.reason ? { reason: req.reason } : {}),
      }),
    });
    if (!resp.ok) throw new Error(`gdprErase failed: ${resp.status}`);
    return resp.json();
  }

  /** Ingest raw text through the extraction pipeline. */
  async ingestText(text: string, sourceId: string = ''): Promise<IngestResult> {
    const body = {
      mode: this.mode,
      text,
      source_id: sourceId,
    };

    const resp = await this.fetch(this.nsUrl('/ingest'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`ingest failed: ${resp.status}`);
    const data = await resp.json();

    return {
      nodesWritten: data.nodes_written ?? 0,
      edgesWritten: data.edges_written ?? 0,
      rejected: data.rejected ?? 0,
    };
  }

  /** Set labels on a source. */
  async labelSource(externalId: string, labels: string[]): Promise<void> {
    const body = {
      mode: this.mode,
      external_id: externalId,
      labels,
    };

    const resp = await this.fetch(this.nsUrl('/sources/label'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`labelSource failed: ${resp.status}`);
  }

  /** Preview or execute connector-specific acquisition workflows. */
  async acquisitionExecution(req: AcquisitionExecutionRequest): Promise<AcquisitionExecutionPlan> {
    const body: Record<string, unknown> = {
      mode: this.mode,
      connectors: req.connectors.map((connector) => ({
        id: connector.id,
        type: connector.type,
        endpoint: connector.endpoint,
        allowed_source_ids: connector.allowedSourceIds,
        default_labels: connector.defaultLabels,
        headers: connector.headers,
      })),
      execute: req.execute ?? false,
      review_before_admission: req.reviewBeforeAdmission ?? false,
    };
    if (req.topK) body.top_k = req.topK;
    if (req.minGapSize) body.min_gap_size = req.minGapSize;
    if (req.maxGaps) body.max_gaps = req.maxGaps;
    if (req.budget) body.budget = req.budget;
    if (req.taskIds) body.task_ids = req.taskIds;
    if (req.allowedSourceIds) body.allowed_source_ids = req.allowedSourceIds;
    if (req.maxResults) body.max_results = req.maxResults;
    if (req.maxAttempts) body.max_attempts = req.maxAttempts;

    const resp = await this.fetch(this.nsUrl('/acquisition/execute'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`acquisitionExecution failed: ${resp.status}`);
    return resp.json();
  }

  async acquisitionReviewCandidates(): Promise<AcquisitionReviewCandidate[]> {
    const response = await this.fetch(this.nsUrl(`/acquisition/review/candidates?mode=${encodeURIComponent(this.mode)}`));
    if (!response.ok) throw new Error(`acquisitionReviewCandidates failed: ${response.status}`);
    return (await response.json()).candidates;
  }

  async decideAcquisitionCandidate(id: string, action: 'approve' | 'reject', actor = '', note = ''): Promise<Record<string, unknown>> {
    if (action !== 'approve' && action !== 'reject') throw new Error('Invalid acquisition decision');
    const response = await this.fetch(this.nsUrl(`/acquisition/review/candidates/${encodeURIComponent(id)}/${action}`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode: this.mode, actor, note }),
    });
    if (!response.ok) throw new Error(`decideAcquisitionCandidate failed: ${response.status}`);
    return response.json();
  }

  async runReviewWorker(request: ReviewWorkerRequest = {}): Promise<Record<string, unknown>> {
    const allowed = request.allowedActions ?? request.allowed_actions;
    const payload: Record<string, unknown> = {
      execute: request.execute ?? false,
    };
    if (request.limit !== undefined) payload.limit = request.limit;
    if (allowed !== undefined) payload.allowed_actions = allowed;
    if (request.evaluator !== undefined) payload.evaluator = request.evaluator;
    const response = await this.fetch(this.nsUrl('/review/worker/cycle'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload),
    });
    if (!response.ok) throw new Error(`runReviewWorker failed: ${response.status}`);
    return response.json();
  }

  async reviewWorkerRuns(): Promise<Record<string, unknown>[]> {
    const response = await this.fetch(this.nsUrl('/review/worker/runs'));
    if (!response.ok) throw new Error(`reviewWorkerRuns failed: ${response.status}`);
    return (await response.json()).runs;
  }

  async acquisitionExecutionReceipts(after?: string): Promise<Record<string, unknown>[]> {
    const params = new URLSearchParams({ mode: this.mode });
    if (after) params.set('after', after);
    const resp = await this.fetch(this.nsUrl(`/acquisition/receipts?${params.toString()}`));
    if (!resp.ok) throw new Error(`acquisitionExecutionReceipts failed: ${resp.status}`);
    const data = await resp.json();
    return data.receipts ?? [];
  }

  async acquisitionRetryCandidates(after?: string): Promise<Record<string, unknown>[]> {
    const params = new URLSearchParams({ mode: this.mode });
    if (after) params.set('after', after);
    const resp = await this.fetch(this.nsUrl(`/acquisition/retry-candidates?${params.toString()}`));
    if (!resp.ok) throw new Error(`acquisitionRetryCandidates failed: ${resp.status}`);
    const data = await resp.json();
    return data.candidates ?? [];
  }

  async acquisitionRetryRecommendations(after?: string): Promise<Record<string, unknown>[]> {
    const params = new URLSearchParams({ mode: this.mode });
    if (after) params.set('after', after);
    const resp = await this.fetch(this.nsUrl(`/acquisition/retry-recommendations?${params.toString()}`));
    if (!resp.ok) throw new Error(`acquisitionRetryRecommendations failed: ${resp.status}`);
    const data = await resp.json();
    return data.recommendations ?? [];
  }

  /** Stage a claim inside an isolated agent memory branch. */
  async branchWrite(branchId: string, req: WriteRequest): Promise<WriteResult> {
    const body: Record<string, unknown> = {
      mode: this.mode,
      content: req.content ?? '',
      source_id: req.sourceId ?? '',
    };
    if (req.labels) body.labels = req.labels;
    if (req.properties) body.properties = req.properties;
    if (req.vector) body.vector = req.vector;
    if (req.modelId) body.model_id = req.modelId;
    if (req.confidence) body.confidence = req.confidence;
    if (req.validFrom) body.valid_from = req.validFrom;
    if (req.dedup) body.dedup = req.dedup;
    if (req.skipDedup) body.skip_dedup = req.skipDedup;
    if (req.provenance) body.provenance = req.provenance;

    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}/write`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`branchWrite failed: ${resp.status}`);
    const data = await resp.json();
    return {
      nodeId: data.node_id ?? '',
      admitted: data.admitted ?? false,
      reason: data.reason,
      conflictIds: data.conflict_ids,
    };
  }

  /** Retrieve merged base and staged branch claims. */
  async branchRetrieve(branchId: string, req: RetrieveRequest): Promise<Result[]> {
    const body = { ...this.buildRetrieveBody(req), mode: this.mode };
    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}/retrieve`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`branchRetrieve failed: ${resp.status}`);
    const data = await resp.json();
    return (data.results ?? []).map(mapResult);
  }

  /** Inspect staged branch nodes, conflicts, and interference blocks. */
  async branchDiff(branchId: string): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}/diff?mode=${encodeURIComponent(this.mode)}`));
    if (!resp.ok) throw new Error(`branchDiff failed: ${resp.status}`);
    return resp.json();
  }

  /** Record an agent endorsement for a staged branch. */
  async branchEndorse(branchId: string, agentId: string, note = ''): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = { agent_id: agentId, mode: this.mode };
    if (note) body.note = note;
    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}/endorse`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok) throw new Error(`branchEndorse failed: ${resp.status}`);
    return resp.json();
  }

  /** List agent endorsements recorded for a staged branch. */
  async branchEndorsements(branchId: string): Promise<Record<string, unknown>[]> {
    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}/endorsements?mode=${encodeURIComponent(this.mode)}`));
    if (!resp.ok) throw new Error(`branchEndorsements failed: ${resp.status}`);
    const data = await resp.json();
    return data.endorsements ?? [];
  }

  /** Promote staged branch claims into the base namespace (returns body on 200 or 409). */
  async branchPromote(branchId: string, opts: BranchPromoteOptions = {}): Promise<Record<string, unknown>> {
    const body: Record<string, unknown> = {};
    if (opts.allowConflicts) body.allow_conflicts = true;
    if (opts.allowInterference) body.allow_interference = true;
    if (opts.requiredQuorum) body.required_quorum = opts.requiredQuorum;
    if (opts.queueBlockedForReview) body.queue_blocked_for_review = true;
    if (opts.actor) body.actor = opts.actor;
    if (opts.reason) body.reason = opts.reason;
    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}/promote?mode=${encodeURIComponent(this.mode)}`), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!resp.ok && resp.status !== 409) throw new Error(`branchPromote failed: ${resp.status}`);
    return resp.json();
  }

  /** Discard all staged claims in a branch. */
  async branchDiscard(branchId: string, reason = ''): Promise<Record<string, unknown>> {
    const params = new URLSearchParams({ mode: this.mode });
    if (reason) params.set('reason', reason);
    const resp = await this.fetch(this.nsUrl(`/branches/${encodeURIComponent(branchId)}?${params.toString()}`), {
      method: 'DELETE',
    });
    if (!resp.ok) throw new Error(`branchDiscard failed: ${resp.status}`);
    return resp.json();
  }

  /** Verify the hash-chained tamper-evident audit log (returns report on 200 or 409). */
  async verifyAuditChain(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/audit/verify'));
    if (!resp.ok && resp.status !== 409) throw new Error(`verifyAuditChain failed: ${resp.status}`);
    return resp.json();
  }

  /** Fetch the latest persisted confidence calibration snapshot. */
  async calibration(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/calibration'));
    if (!resp.ok) throw new Error(`calibration failed: ${resp.status}`);
    return resp.json();
  }

  /** Trigger an on-demand Platt calibration fit for this namespace. */
  async fitCalibration(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/calibration/fit'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({}),
    });
    if (!resp.ok) throw new Error(`fitCalibration failed: ${resp.status}`);
    return resp.json();
  }

  /** Fetch the declarative governance policy for this namespace. */
  async governancePolicy(): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/policy'));
    if (!resp.ok) throw new Error(`governancePolicy failed: ${resp.status}`);
    return resp.json();
  }

  /** Set or update the declarative governance policy for this namespace. */
  async setGovernancePolicy(policy: GovernancePolicy): Promise<Record<string, unknown>> {
    const resp = await this.fetch(this.nsUrl('/policy'), {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(policy),
    });
    if (!resp.ok) throw new Error(`setGovernancePolicy failed: ${resp.status}`);
    return resp.json();
  }

  /** Subscribe to live Server-Sent Events for belief changes and contradiction alerts. */
  async *streamEvents(options: {
    types?: string[];
    sourceId?: string;
    since?: string;
    lastEventId?: string;
    signal?: AbortSignal;
  } = {}): AsyncGenerator<Record<string, unknown>, void, void> {
    const params = new URLSearchParams();
    if (options.types?.length) params.set('types', options.types.join(','));
    if (options.sourceId) params.set('source_id', options.sourceId);
    if (options.since) params.set('since', options.since);
    const headers: Record<string, string> = { Accept: 'text/event-stream' };
    if (options.lastEventId) headers['Last-Event-ID'] = options.lastEventId;

    const qs = params.toString();
    const url = this.nsUrl(`/events/stream${qs ? `?${qs}` : ''}`);
    const resp = await this.fetch(url, { headers, signal: options.signal });
    if (!resp.ok || !resp.body) throw new Error(`streamEvents failed: ${resp.status}`);

    const reader = resp.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    try {
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        let idx = buffer.indexOf('\n');
        while (idx !== -1) {
          const line = buffer.slice(0, idx).trim();
          buffer = buffer.slice(idx + 1);
          if (line.startsWith('data: ')) {
            const raw = line.slice(6).trim();
            if (raw) yield JSON.parse(raw) as Record<string, unknown>;
          }
          idx = buffer.indexOf('\n');
        }
      }
    } finally {
      reader.releaseLock();
    }
  }
}
