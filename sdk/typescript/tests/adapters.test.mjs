import assert from 'node:assert/strict';
import http from 'node:http';
import test from 'node:test';

import { ContextDB, createContextDBTools, ContextDBSessionMemory } from '../dist/index.js';

test('Vercel AI SDK and OpenAI Agents adapters call write, retrieveBudgeted, and feedback', async () => {
  const seen = [];
  const server = http.createServer((req, res) => {
    let body = '';
    req.on('data', (chunk) => { body += chunk; });
    req.on('end', () => {
      seen.push({ method: req.method, url: req.url, body: body ? JSON.parse(body) : null });
      res.setHeader('Content-Type', 'application/json');
      if (req.url?.endsWith('/write')) {
        res.end(JSON.stringify({ node_id: 'ts-node-1', admitted: true }));
        return;
      }
      if (req.url?.endsWith('/retrieve')) {
        res.end(JSON.stringify({
          count: 1,
          token_budget: 256,
          tokens_used: 22,
          counting_method: 'estimated',
          omitted_count: 0,
          truncated: false,
          results: [{
            id: 'ts-node-1',
            namespace: 'agents',
            labels: ['AgentTurn'],
            properties: { content: 'Canary rollout approved' },
            score: 0.92,
            confidence_score: 0.9,
          }],
        }));
        return;
      }
      if (req.url?.endsWith('/useful')) {
        res.end(JSON.stringify({ node_id: 'ts-node-1', action: 'useful', utility: 0.95 }));
        return;
      }
      if (req.url?.endsWith('/belief-diff')) {
        res.end(JSON.stringify({ conflicts: [] }));
        return;
      }
      res.statusCode = 404;
      res.end('{}');
    });
  });

  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const { port } = server.address();
  const db = new ContextDB(`http://127.0.0.1:${port}`);

  try {
    const tools = createContextDBTools(db, { namespace: 'agents', defaultMaxTokens: 256 });
    const w = await tools.remember.execute({ content: 'Canary rollout approved', confidence: 0.9 });
    assert.equal(w.nodeId, 'ts-node-1');
    const r = await tools.recall.execute({ text: 'canary rollout' });
    assert.equal(r.tokenBudget, 256);
    assert.equal(r.results.length, 1);
    await tools.feedback.execute({ nodeId: 'ts-node-1', action: 'useful' });
    await tools.contradictions.execute({});

    const mem = new ContextDBSessionMemory(db, { namespace: 'agents', sessionId: 'sess-7', maxTokens: 256 });
    const turn = await mem.recordTurn('user', 'Check rollout status');
    assert.equal(turn.nodeId, 'ts-node-1');
    const win = await mem.getContextWindow('rollout status');
    assert.equal(win.results.length, 1);
    await mem.markUseful('ts-node-1');
    assert.ok(seen.length >= 6);
  } finally {
    server.close();
  }
});
