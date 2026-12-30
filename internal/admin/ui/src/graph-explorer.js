/**
 * Pure graph layout and summary helpers for Admin UI v2 Graph Explorer.
 */

export function layoutBeliefGraph(graph, width = 760, height = 380) {
  const nodes = Array.isArray(graph?.nodes) ? graph.nodes : []
  const edges = Array.isArray(graph?.edges) ? graph.edges : []
  const cx = width / 2
  const cy = height / 2
  const radius = Math.max(80, Math.min(width, height) * 0.36)

  const positionedNodes = nodes.map((node, i) => {
    const angle = nodes.length === 1 ? 0 : (2 * Math.PI * i) / nodes.length - Math.PI / 2
    const x = nodes.length === 1 ? cx : Math.round(cx + radius * Math.cos(angle))
    const y = nodes.length === 1 ? cy : Math.round(cy + radius * Math.sin(angle))
    const cred = typeof node.source_credibility === 'number' ? node.source_credibility : 0.5
    return {
      ...node,
      x,
      y,
      credibilityTier: node.quarantined ? 'quarantined' : cred >= 0.75 ? 'high' : cred >= 0.4 ? 'medium' : 'low',
    }
  })

  const byId = new Map(positionedNodes.map((n) => [n.id, n]))
  const positionedEdges = edges
    .filter((e) => byId.has(e.src) && byId.has(e.dst))
    .map((e) => {
      const s = byId.get(e.src)
      const d = byId.get(e.dst)
      return {
        ...e,
        x1: s.x,
        y1: s.y,
        x2: d.x,
        y2: d.y,
        kind: e.type === 'contradicts' ? 'contradicts' : e.type === 'derived_from' ? 'derived_from' : 'supports',
      }
    })

  return {
    width,
    height,
    nodes: positionedNodes,
    edges: positionedEdges,
    contradictionClusters: Array.isArray(graph?.contradiction_clusters) ? graph.contradiction_clusters : [],
    derivedChains: Array.isArray(graph?.derived_chains) ? graph.derived_chains : [],
  }
}
