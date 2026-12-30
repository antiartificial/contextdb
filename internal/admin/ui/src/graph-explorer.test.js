import assert from 'node:assert/strict'
import test from 'node:test'
import { layoutBeliefGraph } from './graph-explorer.js'

test('layoutBeliefGraph positions nodes, classifies credibility tiers, and maps edges', () => {
  const layout = layoutBeliefGraph({
    nodes: [
      { id: 'n1', text: 'Claim A', source_id: 's1', confidence: 0.9, source_credibility: 0.9, quarantined: false },
      { id: 'n2', text: 'Claim B', source_id: 's2', confidence: 0.4, source_credibility: 0.25, quarantined: true },
    ],
    edges: [
      { id: 'e1', src: 'n1', dst: 'n2', type: 'contradicts', weight: 0.9 },
      { id: 'e2', src: 'n2', dst: 'missing', type: 'derived_from', weight: 0.8 },
    ],
    contradiction_clusters: [{ id: 'c1', node_ids: ['n1', 'n2'], edges: 1 }],
    derived_chains: [{ node_ids: ['n2', 'n1'], length: 2 }],
  })
  assert.equal(layout.nodes.length, 2)
  assert.equal(layout.nodes[0].credibilityTier, 'high')
  assert.equal(layout.nodes[1].credibilityTier, 'quarantined')
  assert.equal(layout.edges.length, 1)
  assert.equal(layout.edges[0].kind, 'contradicts')
  assert.equal(layout.contradictionClusters.length, 1)
  assert.equal(layout.derivedChains.length, 1)
})
