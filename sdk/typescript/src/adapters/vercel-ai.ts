import type { ContextDB } from '../client.js';

export interface VercelAIToolDefinition<TArgs = Record<string, unknown>, TResult = unknown> {
  description: string;
  parameters: Record<string, unknown>;
  execute: (args: TArgs) => Promise<TResult>;
}

export interface VercelAIToolsOptions {
  namespace: string;
  mode?: string;
  defaultSourceId?: string;
  defaultMaxTokens?: number;
}

/**
 * Create Vercel AI SDK-compatible tool definitions backed by ContextDB.
 * Spread the returned object directly into `generateText({ tools })` or `streamText({ tools })`.
 */
export function createContextDBTools(db: ContextDB, options: VercelAIToolsOptions) {
  const ns = db.namespace(options.namespace, options.mode ?? 'agent_memory');
  const defaultSource = options.defaultSourceId ?? 'vercel-ai';
  const defaultMaxTokens = options.defaultMaxTokens ?? 1200;

  const remember: VercelAIToolDefinition<{
    content: string;
    sourceId?: string;
    confidence?: number;
    labels?: string[];
  }> = {
    description: 'Store a durable claim or agent memory in ContextDB with source attribution.',
    parameters: {
      type: 'object',
      required: ['content'],
      properties: {
        content: { type: 'string', description: 'Fact or memory to remember' },
        sourceId: { type: 'string', description: 'Originating source identifier' },
        confidence: { type: 'number', minimum: 0, maximum: 1 },
        labels: { type: 'array', items: { type: 'string' } },
      },
    },
    execute: async (args) =>
      ns.write({
        content: args.content,
        sourceId: args.sourceId ?? defaultSource,
        confidence: args.confidence,
        labels: args.labels,
      }),
  };

  const recall: VercelAIToolDefinition<{
    text: string;
    topK?: number;
    maxTokens?: number;
    excludeSources?: string[];
  }> = {
    description: 'Recall relevant memories within a token budget with epistemic score breakdowns.',
    parameters: {
      type: 'object',
      required: ['text'],
      properties: {
        text: { type: 'string', description: 'Search query' },
        topK: { type: 'number' },
        maxTokens: { type: 'number' },
        excludeSources: { type: 'array', items: { type: 'string' } },
      },
    },
    execute: async (args) =>
      ns.retrieveBudgeted({
        text: args.text,
        topK: args.topK ?? 8,
        maxTokens: args.maxTokens ?? defaultMaxTokens,
        excludeSourceIds: args.excludeSources,
      }),
  };

  const contradictions: VercelAIToolDefinition<Record<string, never>> = {
    description: 'Inspect conflicting beliefs and evidence chains in the active namespace.',
    parameters: { type: 'object', properties: {} },
    execute: async () => ns.beliefDiff(),
  };

  const feedback: VercelAIToolDefinition<{
    nodeId: string;
    action: 'validate' | 'refute' | 'useful' | 'stale';
    reason?: string;
  }> = {
    description: 'Record validation, refutation, utility, or staleness feedback on a retrieved claim.',
    parameters: {
      type: 'object',
      required: ['nodeId', 'action'],
      properties: {
        nodeId: { type: 'string' },
        action: { type: 'string', enum: ['validate', 'refute', 'useful', 'stale'] },
        reason: { type: 'string' },
      },
    },
    execute: async (args) => {
      switch (args.action) {
        case 'validate':
          return ns.validateClaim(args.nodeId);
        case 'refute':
          return ns.refuteClaim(args.nodeId, args.reason ?? '');
        case 'useful':
          return ns.markUseful(args.nodeId);
        case 'stale':
          return ns.markStale(args.nodeId, args.reason ?? '');
      }
    },
  };

  return { remember, recall, contradictions, feedback };
}
