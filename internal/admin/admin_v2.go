package admin

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/dsl"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

type adminGraphNode struct {
	ID                string   `json:"id"`
	Text              string   `json:"text"`
	SourceID          string   `json:"source_id,omitempty"`
	Labels            []string `json:"labels,omitempty"`
	Confidence        float64  `json:"confidence"`
	SourceCredibility float64  `json:"source_credibility"`
	Quarantined       bool     `json:"quarantined"`
}

type adminGraphEdge struct {
	ID     string  `json:"id"`
	Src    string  `json:"src"`
	Dst    string  `json:"dst"`
	Type   string  `json:"type"`
	Weight float64 `json:"weight"`
}

type adminContradictionCluster struct {
	ID      string   `json:"id"`
	NodeIDs []string `json:"node_ids"`
	Edges   int      `json:"edges"`
}

type adminDerivedChain struct {
	NodeIDs []string `json:"node_ids"`
	Length  int      `json:"length"`
}

func (h *adminHandler) registerV2Routes() {
	h.mux.HandleFunc("GET /admin/api/graph", h.handleGraphExplorer)
	h.mux.HandleFunc("POST /admin/api/dsl", h.handleDSLWorkbench)
	h.mux.HandleFunc("POST /admin/api/quarantine", h.handleQuarantineTriage)
}

func (h *adminHandler) handleGraphExplorer(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	limit := parseAdminLimit(r.URL.Query().Get("limit"), 80, 300)

	nodes, err := h.graph.ValidAt(r.Context(), ns, time.Now(), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Confidence > nodes[j].Confidence })
	if len(nodes) > limit {
		nodes = nodes[:limit]
	}

	nodeSet := make(map[uuid.UUID]bool, len(nodes))
	sourceCache := make(map[string]*core.Source)
	outNodes := make([]adminGraphNode, 0, len(nodes))
	for _, n := range nodes {
		nodeSet[n.ID] = true
		srcID, _ := n.Properties["source_id"].(string)
		cred := 0.5
		quarantined := false
		if srcID != "" {
			src, seen := sourceCache[srcID]
			if !seen {
				src, _ = h.graph.GetSourceByExternalID(r.Context(), ns, srcID)
				sourceCache[srcID] = src
			}
			if src != nil {
				cred = src.EffectiveCredibility()
				for _, lbl := range src.Labels {
					if strings.EqualFold(lbl, "quarantined") {
						quarantined = true
					}
				}
			}
		}
		text, _ := n.Properties["text"].(string)
		outNodes = append(outNodes, adminGraphNode{
			ID:                n.ID.String(),
			Text:              text,
			SourceID:          srcID,
			Labels:            n.Labels,
			Confidence:        n.Confidence,
			SourceCredibility: cred,
			Quarantined:       quarantined,
		})
	}

	seenEdge := make(map[uuid.UUID]bool)
	outEdges := make([]adminGraphEdge, 0)
	contradictAdj := make(map[string]map[string]bool)
	derivedNext := make(map[string][]string)

	for _, n := range nodes {
		edges, err := h.graph.GetEdges(r.Context(), ns, n.ID)
		if err != nil {
			continue
		}
		for _, e := range edges {
			if seenEdge[e.ID] || !nodeSet[e.Src] || !nodeSet[e.Dst] {
				continue
			}
			seenEdge[e.ID] = true
			srcStr := e.Src.String()
			dstStr := e.Dst.String()
			outEdges = append(outEdges, adminGraphEdge{
				ID:     e.ID.String(),
				Src:    srcStr,
				Dst:    dstStr,
				Type:   e.Type,
				Weight: e.Weight,
			})
			switch e.Type {
			case core.EdgeContradicts:
				if contradictAdj[srcStr] == nil {
					contradictAdj[srcStr] = make(map[string]bool)
				}
				if contradictAdj[dstStr] == nil {
					contradictAdj[dstStr] = make(map[string]bool)
				}
				contradictAdj[srcStr][dstStr] = true
				contradictAdj[dstStr][srcStr] = true
			case core.EdgeDerivedFrom:
				derivedNext[srcStr] = append(derivedNext[srcStr], dstStr)
			}
		}
	}

	// Connected components of contradiction edges.
	visited := make(map[string]bool)
	clusters := make([]adminContradictionCluster, 0)
	for start := range contradictAdj {
		if visited[start] {
			continue
		}
		var comp []string
		edgePairs := 0
		queue := []string{start}
		visited[start] = true
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			comp = append(comp, cur)
			for nb := range contradictAdj[cur] {
				edgePairs++
				if !visited[nb] {
					visited[nb] = true
					queue = append(queue, nb)
				}
			}
		}
		sort.Strings(comp)
		clusters = append(clusters, adminContradictionCluster{
			ID:      "cluster-" + comp[0][:8],
			NodeIDs: comp,
			Edges:   edgePairs / 2,
		})
	}
	sort.Slice(clusters, func(i, j int) bool { return len(clusters[i].NodeIDs) > len(clusters[j].NodeIDs) })

	// Trace derived_from provenance chains.
	chains := make([]adminDerivedChain, 0)
	for start := range derivedNext {
		chain := []string{start}
		seen := map[string]bool{start: true}
		cur := start
		for len(derivedNext[cur]) > 0 && len(chain) < 12 {
			next := derivedNext[cur][0]
			if seen[next] {
				break
			}
			seen[next] = true
			chain = append(chain, next)
			cur = next
		}
		if len(chain) > 1 {
			chains = append(chains, adminDerivedChain{NodeIDs: chain, Length: len(chain)})
		}
	}
	sort.Slice(chains, func(i, j int) bool { return chains[i].Length > chains[j].Length })

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"namespace":              ns,
		"nodes":                  outNodes,
		"edges":                  outEdges,
		"contradiction_clusters": clusters,
		"derived_chains":         chains,
	})
}

func (h *adminHandler) handleDSLWorkbench(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace      string   `json:"namespace"`
		Mode           string   `json:"mode,omitempty"`
		Query          string   `json:"query"`
		MaxTokens      int      `json:"max_tokens,omitempty"`
		ExcludeSources []string `json:"exclude_sources,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	if strings.TrimSpace(req.Query) == "" {
		http.Error(w, "query is required", http.StatusBadRequest)
		return
	}
	parsed, err := dsl.Parse(req.Query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	retReq := dsl.ToRetrieveRequest(parsed)
	if req.MaxTokens > 0 {
		retReq.MaxTokens = req.MaxTokens
	}
	for _, s := range req.ExcludeSources {
		if trimmed := strings.TrimSpace(s); trimmed != "" {
			retReq.ExcludeSourceIDs = append(retReq.ExcludeSourceIDs, trimmed)
		}
	}

	mode := namespace.Mode(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = namespace.ModeGeneral
	}
	handle := h.db.Namespace(ns, mode)

	if retReq.MaxTokens > 0 {
		budgeted, err := handle.RetrieveBudgeted(r.Context(), retReq)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		filtered := dsl.FilterClientResults(budgeted.Results, parsed)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"namespace":       ns,
			"query":           req.Query,
			"count":           len(filtered),
			"results":         formatWorkbenchResults(filtered),
			"token_budget":    budgeted.TokenBudget,
			"tokens_used":     budgeted.TokensUsed,
			"counting_method": budgeted.CountingMethod,
			"omitted_count":   budgeted.OmittedCount,
			"truncated":       budgeted.Truncated,
			"exclude_sources": retReq.ExcludeSourceIDs,
		})
		return
	}

	results, err := handle.Retrieve(r.Context(), retReq)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	filtered := dsl.FilterClientResults(results, parsed)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"namespace":       ns,
		"query":           req.Query,
		"count":           len(filtered),
		"results":         formatWorkbenchResults(filtered),
		"exclude_sources": retReq.ExcludeSourceIDs,
	})
}

func formatWorkbenchResults(results []client.Result) []map[string]any {
	out := make([]map[string]any, len(results))
	for i, r := range results {
		text, _ := r.Node.Properties["text"].(string)
		src, _ := r.Node.Properties["source_id"].(string)
		out[i] = map[string]any{
			"id":               r.Node.ID.String(),
			"text":             text,
			"source_id":        src,
			"labels":           r.Node.Labels,
			"score":            r.Score,
			"similarity_score": r.SimilarityScore,
			"confidence_score": r.ConfidenceScore,
			"recency_score":    r.RecencyScore,
			"utility_score":    r.UtilityScore,
			"score_breakdown": map[string]float64{
				"similarity": r.Breakdown.Similarity,
				"confidence": r.Breakdown.Confidence,
				"recency":    r.Breakdown.Recency,
				"utility":    r.Breakdown.Utility,
			},
			"retrieval_source": r.RetrievalSource,
		}
	}
	return out
}

func (h *adminHandler) handleQuarantineTriage(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Namespace      string   `json:"namespace"`
		SourceID       string   `json:"source_id,omitempty"`
		SourceIDs      []string `json:"source_ids,omitempty"`
		MinRefutations int      `json:"min_refutations,omitempty"`
		MaxCredibility float64  `json:"max_credibility,omitempty"`
		Execute        bool     `json:"execute,omitempty"`
		Rollback       bool     `json:"rollback,omitempty"`
		Reason         string   `json:"reason,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ns := strings.TrimSpace(req.Namespace)
	if ns == "" {
		ns = "default"
	}
	ns = h.scopedNamespace(r.Context(), ns)
	handle := h.db.Namespace(ns, namespace.ModeGeneral)

	if req.Rollback {
		srcID := strings.TrimSpace(req.SourceID)
		if srcID == "" {
			http.Error(w, "source_id is required for rollback", http.StatusBadRequest)
			return
		}
		src, err := h.graph.GetSourceByExternalID(r.Context(), ns, srcID)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		var remaining []string
		if src != nil {
			for _, lbl := range src.Labels {
				if !strings.EqualFold(lbl, "quarantined") {
					remaining = append(remaining, lbl)
				}
			}
		}
		if err := handle.LabelSource(r.Context(), srcID, remaining); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"namespace":   ns,
			"source_id":   srcID,
			"rolled_back": true,
			"labels":      remaining,
		})
		return
	}

	plan, err := handle.SourceQuarantine(r.Context(), client.SourceQuarantineRequest{
		SourceID:                  strings.TrimSpace(req.SourceID),
		SourceRefutationThreshold: req.MinRefutations,
		SourceTrustThreshold:      req.MaxCredibility,
		Execute:                   req.Execute,
		Labels:                    []string{"quarantined"},
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(plan)
}
