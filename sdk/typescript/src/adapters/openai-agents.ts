import type { ContextDB } from '../client.js';
import type { BudgetedRetrieveResult, WriteResult } from '../types.js';

export interface OpenAIAgentsMemoryOptions {
  namespace: string;
  sessionId: string;
  maxTokens?: number;
}

/**
 * Drop-in session memory helper for OpenAI Agents SDK loops.
 * Stores turns with session labels and packs relevant prior turns within a token budget.
 */
export class ContextDBSessionMemory {
  private readonly db: ContextDB;
  private readonly namespace: string;
  private readonly sessionId: string;
  private readonly maxTokens: number;

  constructor(db: ContextDB, options: OpenAIAgentsMemoryOptions) {
    this.db = db;
    this.namespace = options.namespace;
    this.sessionId = options.sessionId;
    this.maxTokens = options.maxTokens ?? 1200;
  }

  async recordTurn(role: 'user' | 'assistant' | 'tool', content: string, confidence = 0.85): Promise<WriteResult> {
    const ns = this.db.namespace(this.namespace, 'agent_memory');
    return ns.write({
      content,
      sourceId: `openai-agent:${this.sessionId}:${role}`,
      confidence,
      labels: ['AgentTurn', `session:${this.sessionId}`, role],
      properties: { role, session_id: this.sessionId },
    });
  }

  async getContextWindow(query: string, topK = 10, maxTokens?: number): Promise<BudgetedRetrieveResult> {
    const ns = this.db.namespace(this.namespace, 'agent_memory');
    return ns.retrieveBudgeted({
      text: query,
      topK,
      maxTokens: maxTokens ?? this.maxTokens,
      labels: [`session:${this.sessionId}`],
    });
  }

  async markUseful(nodeId: string): Promise<void> {
    const ns = this.db.namespace(this.namespace, 'agent_memory');
    await ns.markUseful(nodeId);
  }
}
