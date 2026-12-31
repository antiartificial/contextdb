/** Structured provenance chain binding a claim to its agent, tool call, and source. */
export interface Provenance {
  agent_id?: string;
  session_id?: string;
  tool_call_id?: string;
  prompt_sha256?: string;
  source_url?: string;
  captured_at?: string;
}

/** Options controlling conflict, interference, and quorum gates during branch promotion. */
export interface BranchPromoteOptions {
  allowConflicts?: boolean;
  allowInterference?: boolean;
  requiredQuorum?: number;
  queueBlockedForReview?: boolean;
  actor?: string;
  reason?: string;
}

/** Layer specification for cross-namespace virtual read views. */
export interface ViewLayer {
  namespace: string;
  weight?: number;
  mode?: string;
}

/** Request to query across multiple namespaces through a weighted virtual read view. */
export interface ViewRetrieveRequest extends RetrieveRequest {
  layers: ViewLayer[];
}

/** Declarative namespace governance policy. */
export interface GovernancePolicy {
  default_ttl_seconds?: number;
  pii_redaction?: boolean;
  pii_patterns?: string[];
  allowed_sources?: string[];
  denied_sources?: string[];
  required_labels?: string[];
  abac_tags?: Record<string, string>;
}

/** Dynamic API key creation request. */
export interface CreateAPIKeyRequest {
  tenant: string;
  name?: string;
  permissions?: string[];
  ttlSeconds?: number;
  expiresAt?: string;
}

/** Request to write a node. */
export interface WriteRequest {
  content?: string;
  sourceId?: string;
  labels?: string[];
  properties?: Record<string, string>;
  vector?: number[];
  modelId?: string;
  confidence?: number;
  validFrom?: string;
  memType?: string;
  dedup?: boolean;
  skipDedup?: boolean;
  provenance?: Provenance;
}

/** Result of a write operation. */
export interface WriteResult {
  nodeId: string;
  admitted: boolean;
  reason?: string;
  conflictIds?: string[];
}

/** Request to retrieve nodes. */
export interface RetrieveRequest {
  vector?: number[];
  vectors?: number[][];
  text?: string;
  seedIds?: string[];
  topK?: number;
  candidateK?: number;
  rerankK?: number;
  labels?: string[];
  scoreParams?: ScoreParams;
  /** Legacy valid-time anchor. */
  asOf?: string;
  /** ISO 8601 valid-time anchor. */
  validAt?: string;
  /** ISO 8601 transaction-time cutoff. */
  knownAt?: string;
  includeSourceIds?: string[];
  excludeSourceIds?: string[];
  /** Optional token budget for packed retrieval envelopes. */
  maxTokens?: number;
}

/** Scoring parameter overrides. */
export interface ScoreParams {
  similarityWeight?: number;
  confidenceWeight?: number;
  recencyWeight?: number;
  utilityWeight?: number;
  decayAlpha?: number;
}

/** Weighted score component contributions. */
export interface ScoreBreakdown {
  similarity: number;
  confidence: number;
  recency: number;
  utility: number;
}

/** A single retrieval result. */
export interface Result {
  id: string;
  namespace: string;
  labels: string[];
  properties: Record<string, unknown>;
  score: number;
  similarityScore: number;
  confidenceScore: number;
  recencyScore: number;
  utilityScore: number;
  scoreBreakdown: ScoreBreakdown;
  retrievalSource: string;
}

/** Token-budgeted retrieval envelope. */
export interface BudgetedRetrieveResult {
  results: Result[];
  tokenBudget: number;
  tokensUsed: number;
  countingMethod: string;
  omittedCount: number;
  truncated: boolean;
}

/** Result of a text ingestion. */
export interface IngestResult {
  nodesWritten: number;
  edgesWritten: number;
  rejected: number;
}

/** Result of a feedback action (validate, refute, useful, stale). */
export interface FeedbackResult {
  nodeId: string;
  action: string;
  confidence: number;
  utility: number;
  sourceId?: string;
  sourceCredibility?: number;
  reason?: string;
}

/** Request to compare ranking factors of two nodes. */
export interface ExplainRankRequest {
  nodeId: string;
  otherNodeId: string;
  text?: string;
  vector?: number[];
  asOf?: string;
  maxDepth?: number;
  scoreParams?: ScoreParams;
}

/** Request to persist an operator review workflow decision. */
export interface ReviewDecisionRequest {
  reviewId: string;
  status: 'open' | 'assigned' | 'resolved' | 'snoozed' | string;
  owner?: string;
  decision?: string;
  note?: string;
  recheckAt?: string;
}

/** Request to erase data under GDPR. */
export interface GDPREraseRequest {
  sourceId?: string;
  entityName?: string;
  nodeIds?: string[];
  reason?: string;
}

/** Connector used by acquisition execution workflows. */
export interface AcquisitionConnector {
  id: string;
  type: 'search' | 'crawler' | string;
  endpoint?: string;
  allowedSourceIds?: string[];
  defaultLabels?: string[];
  headers?: Record<string, string>;
}

/** Request for acquisition planner execution previews or execution. */
export interface AcquisitionExecutionRequest {
  topK?: number;
  minGapSize?: number;
  maxGaps?: number;
  budget?: number;
  taskIds?: string[];
  connectors: AcquisitionConnector[];
  allowedSourceIds?: string[];
  maxResults?: number;
  maxAttempts?: number;
  execute?: boolean;
  reviewBeforeAdmission?: boolean;
}

/** Result returned by acquisition connector workflows. */
export interface AcquisitionExecutionPlan {
  namespace: string;
  dry_run: boolean;
  executed: boolean;
  planned_at: string;
  plan: Record<string, unknown>;
  connectors: Record<string, unknown>[];
  runs: Record<string, unknown>[];
  summary: Record<string, number>;
}

export interface ReviewWorkerRequest {
  execute?: boolean;
  limit?: number;
  allowedActions?: string[];
  /** @deprecated Prefer camelCase allowedActions. */
  allowed_actions?: string[];
  evaluator?: 'rules' | 'webhook';
}

export interface AcquisitionReviewCandidate {
  candidate_id: string;
  namespace: string;
  node_id: string;
  content: string;
  source_id: string;
  created_at: string;
  [key: string]: unknown;
}
