package compact

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

// SleepConsolidateRequest controls on-demand or scheduled episodic-to-semantic consolidation.
type SleepConsolidateRequest struct {
	Namespace           string        `json:"namespace,omitempty"`
	AgeThreshold        time.Duration `json:"age_threshold,omitempty"`
	MinClusterSize      int           `json:"min_cluster_size,omitempty"`
	SimilarityThreshold float64       `json:"similarity_threshold,omitempty"`
	ArchiveOriginals    bool          `json:"archive_originals,omitempty"`
	DryRun              bool          `json:"dry_run,omitempty"`
}

// ConsolidatedCluster summarizes one distilled semantic fact and its source episodes.
type ConsolidatedCluster struct {
	SemanticNodeID uuid.UUID   `json:"semantic_node_id,omitempty"`
	SummaryText    string      `json:"summary_text"`
	Confidence     float64     `json:"confidence"`
	EpisodeIDs     []uuid.UUID `json:"episode_ids"`
	ArchivedCount  int         `json:"archived_count"`
}

// SleepConsolidateReport describes the result of a consolidation pass.
type SleepConsolidateReport struct {
	Namespace          string                `json:"namespace"`
	DryRun             bool                  `json:"dry_run"`
	EvaluatedEpisodes  int                   `json:"evaluated_episodes"`
	ClustersCreated    int                   `json:"clusters_created"`
	EpisodesArchived   int                   `json:"episodes_archived"`
	Clusters           []ConsolidatedCluster `json:"clusters"`
	CompletedAt        time.Time             `json:"completed_at"`
}

// SleepConsolidate clusters aged episodic nodes into durable semantic facts linked
// via derived_from edges, optionally archiving raw episodes while preserving full
// bitemporal history and provenance. Works deterministically without an LLM.
func SleepConsolidate(
	ctx context.Context,
	graph store.GraphStore,
	vecs store.VectorIndex,
	evlog store.EventLog,
	req SleepConsolidateRequest,
) (*SleepConsolidateReport, error) {
	if strings.TrimSpace(req.Namespace) == "" {
		return nil, fmt.Errorf("sleep consolidate: namespace is required")
	}
	if req.MinClusterSize <= 0 {
		req.MinClusterSize = 2
	}
	if req.SimilarityThreshold <= 0 {
		req.SimilarityThreshold = 0.72
	}

	now := time.Now().UTC()
	cutoff := now.Add(-req.AgeThreshold)

	active, err := graph.ValidAt(ctx, req.Namespace, now, nil)
	if err != nil {
		return nil, fmt.Errorf("sleep consolidate: list valid nodes: %w", err)
	}

	episodes := make([]core.Node, 0)
	for _, n := range active {
		if !isEpisodicCandidate(n) {
			continue
		}
		if consolidated, _ := n.Properties["consolidated"].(bool); consolidated {
			continue
		}
		if req.AgeThreshold > 0 && n.TxTime.After(cutoff) {
			continue
		}
		episodes = append(episodes, n)
	}
	sort.Slice(episodes, func(i, j int) bool {
		return episodes[i].TxTime.Before(episodes[j].TxTime)
	})

	clusters := clusterEpisodes(episodes, req.SimilarityThreshold)
	report := &SleepConsolidateReport{
		Namespace:         req.Namespace,
		DryRun:            req.DryRun,
		EvaluatedEpisodes: len(episodes),
		Clusters:          make([]ConsolidatedCluster, 0),
		CompletedAt:       now,
	}

	for _, group := range clusters {
		if len(group) < req.MinClusterSize {
			continue
		}
		summary, centroid, conf := distillEpisodeCluster(group)
		epIDs := make([]uuid.UUID, len(group))
		for i, n := range group {
			epIDs[i] = n.ID
		}
		item := ConsolidatedCluster{
			SummaryText: summary,
			Confidence:  conf,
			EpisodeIDs:  epIDs,
		}
		if !req.DryRun {
			semID := uuid.New()
			item.SemanticNodeID = semID
			props := map[string]any{
				"text":                  summary,
				"mem_type":              string(core.MemorySemantic),
				"source_id":             "consolidator:sleep",
				"consolidated_from_cnt": len(group),
			}
			semNode := core.Node{
				ID:            semID,
				Namespace:     req.Namespace,
				Labels:        []string{"Semantic", "Consolidated"},
				Properties:    props,
				Vector:        centroid,
				Fingerprint:   core.ContentFingerprint(summary),
				ValidFrom:     now,
				TxTime:        now,
				Confidence:    conf,
				EpistemicType: core.EpistemicInference,
			}
			if err := graph.UpsertNode(ctx, semNode); err != nil {
				return nil, fmt.Errorf("sleep consolidate: upsert semantic node: %w", err)
			}
			if vecs != nil && len(centroid) > 0 {
				nID := semID
				_ = vecs.Index(ctx, core.VectorEntry{
					ID:        semID,
					NodeID:    &nID,
					Namespace: req.Namespace,
					Vector:    centroid,
					Text:      summary,
					CreatedAt: now,
				})
				if reg, ok := vecs.(interface{ RegisterNode(core.Node) }); ok {
					reg.RegisterNode(semNode)
				}
			}
			for _, ep := range group {
				_ = graph.UpsertEdge(ctx, core.Edge{
					ID:        uuid.New(),
					Namespace: req.Namespace,
					Src:       semID,
					Dst:       ep.ID,
					Type:      core.EdgeDerivedFrom,
					Weight:    1.0,
					ValidFrom: now,
					TxTime:    now,
				})
				if req.ArchiveOriginals {
					if err := graph.RetractNode(ctx, req.Namespace, ep.ID, "archived after episodic-to-semantic consolidation", now); err == nil {
						item.ArchivedCount++
						report.EpisodesArchived++
					}
				} else {
					epCopy := ep
					if epCopy.Properties == nil {
						epCopy.Properties = make(map[string]any)
					}
					epCopy.Properties["consolidated"] = true
					epCopy.Properties["consolidated_into"] = semID.String()
					epCopy.TxTime = now
					_ = graph.UpsertNode(ctx, epCopy)
				}
			}
		}
		report.ClustersCreated++
		report.Clusters = append(report.Clusters, item)
	}

	if !req.DryRun && evlog != nil && report.ClustersCreated > 0 {
		payload, _ := json.Marshal(map[string]any{
			"clusters_created":  report.ClustersCreated,
			"episodes_archived": report.EpisodesArchived,
			"evaluated":         report.EvaluatedEpisodes,
		})
		_ = store.AppendChainedEvent(ctx, evlog, store.Event{
			ID:        uuid.New(),
			Namespace: req.Namespace,
			Type:      store.EventType("memory_consolidated"),
			Payload:   payload,
			TxTime:    now,
		})
	}
	return report, nil
}

func isEpisodicCandidate(n core.Node) bool {
	if mt, _ := n.Properties["mem_type"].(string); strings.EqualFold(mt, string(core.MemoryEpisodic)) {
		return true
	}
	return n.HasLabel("Episode") || n.HasLabel("Episodic")
}

func clusterEpisodes(nodes []core.Node, simThreshold float64) [][]core.Node {
	used := make([]bool, len(nodes))
	var groups [][]core.Node
	for i := range nodes {
		if used[i] {
			continue
		}
		used[i] = true
		group := []core.Node{nodes[i]}
		for j := i + 1; j < len(nodes); j++ {
			if used[j] {
				continue
			}
			if episodesRelated(nodes[i], nodes[j], simThreshold) {
				used[j] = true
				group = append(group, nodes[j])
			}
		}
		groups = append(groups, group)
	}
	return groups
}

func episodesRelated(a, b core.Node, simThreshold float64) bool {
	if len(a.Vector) > 0 && len(a.Vector) == len(b.Vector) {
		if core.CosineSimilarity(a.Vector, b.Vector) >= simThreshold {
			return true
		}
	}
	ta := store.LexicalTerms(core.NodeText(a))
	tb := store.LexicalTerms(core.NodeText(b))
	if len(ta) == 0 || len(tb) == 0 {
		return false
	}
	set := make(map[string]bool, len(ta))
	for _, t := range ta {
		if len(t) >= 4 {
			set[t] = true
		}
	}
	shared := 0
	for _, t := range tb {
		if len(t) >= 4 && set[t] {
			shared++
		}
	}
	return shared >= 2
}

func distillEpisodeCluster(group []core.Node) (string, []float32, float64) {
	texts := make([]string, 0, len(group))
	seen := make(map[string]bool, len(group))
	var confSum float64
	var centroid []float32
	vecCount := 0
	for _, n := range group {
		t := strings.TrimSpace(core.NodeText(n))
		if t != "" && !seen[strings.ToLower(t)] {
			seen[strings.ToLower(t)] = true
			texts = append(texts, t)
		}
		c := n.Confidence
		if c <= 0 {
			c = 0.5
		}
		confSum += c
		if len(n.Vector) > 0 {
			if centroid == nil {
				centroid = make([]float32, len(n.Vector))
			}
			if len(n.Vector) == len(centroid) {
				for i, v := range n.Vector {
					centroid[i] += v
				}
				vecCount++
			}
		}
	}
	if vecCount > 0 {
		var norm float64
		for i := range centroid {
			centroid[i] /= float32(vecCount)
			norm += float64(centroid[i]) * float64(centroid[i])
		}
		if norm > 0 {
			s := float32(1.0 / math.Sqrt(norm))
			for i := range centroid {
				centroid[i] *= s
			}
		}
	}
	avgConf := confSum / float64(len(group))
	boosted := math.Min(0.95, avgConf+0.05*float64(len(group)-1))
	summary := fmt.Sprintf("Consolidated semantic memory (%d episodes): %s", len(group), strings.Join(texts, "; "))
	return summary, centroid, boosted
}
