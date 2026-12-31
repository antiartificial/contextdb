package client

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/ingest"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/store"
)

// BranchNamespace returns the isolated overlay namespace key for a branch.
func BranchNamespace(baseNS, branchID string) string {
	clean := strings.TrimSpace(branchID)
	clean = strings.ReplaceAll(clean, "/", "_")
	return baseNS + "@branch/" + clean
}

// BranchConflict pairs a staged branch claim against a conflicting claim in the base namespace.
type BranchConflict struct {
	BranchNodeID    uuid.UUID `json:"branch_node_id"`
	BranchContent   string    `json:"branch_content"`
	BranchConf      float64   `json:"branch_confidence"`
	BaseNodeID      uuid.UUID `json:"base_node_id"`
	BaseContent     string    `json:"base_content"`
	BaseConf        float64   `json:"base_confidence"`
	Reason          string    `json:"reason"`
	Similarity      float64   `json:"similarity,omitempty"`
	InterferenceHit bool      `json:"interference_blocked"`
}

// BranchEndorsement records an independent agent's approval of a staged branch.
type BranchEndorsement struct {
	AgentID    string    `json:"agent_id"`
	Note       string    `json:"note,omitempty"`
	EndorsedAt time.Time `json:"endorsed_at"`
}

// BranchDiff summarizes staged changes in a branch relative to its base namespace.
type BranchDiff struct {
	BaseNamespace       string              `json:"base_namespace"`
	BranchID            string              `json:"branch_id"`
	BranchNamespace     string              `json:"branch_namespace"`
	StagedCount         int                 `json:"staged_count"`
	StagedNodes         []core.Node         `json:"staged_nodes"`
	Conflicts           []BranchConflict    `json:"conflicts"`
	InterferenceBlocked []BranchConflict    `json:"interference_blocked"`
	Endorsements        []BranchEndorsement `json:"endorsements,omitempty"`
}

// BranchPromoteOptions controls conflict, interference, and quorum gates during promotion.
type BranchPromoteOptions struct {
	AllowConflicts        bool   `json:"allow_conflicts,omitempty"`
	AllowInterference     bool   `json:"allow_interference,omitempty"`
	RequiredQuorum        int    `json:"required_quorum,omitempty"`
	QueueBlockedForReview bool   `json:"queue_blocked_for_review,omitempty"`
	Actor                 string `json:"actor,omitempty"`
	Reason                string `json:"reason,omitempty"`
}

// BranchPromotionResult reports the outcome of promoting a branch into base.
type BranchPromotionResult struct {
	Promoted            bool                `json:"promoted"`
	BaseNamespace       string              `json:"base_namespace"`
	BranchID            string              `json:"branch_id"`
	PromotedCount       int                 `json:"promoted_count"`
	PromotedNodeIDs     []uuid.UUID         `json:"promoted_node_ids,omitempty"`
	Conflicts           []BranchConflict    `json:"conflicts,omitempty"`
	InterferenceBlocked []BranchConflict    `json:"interference_blocked,omitempty"`
	EndorsementCount    int                 `json:"endorsement_count,omitempty"`
	RequiredQuorum      int                 `json:"required_quorum,omitempty"`
	Endorsements        []BranchEndorsement `json:"endorsements,omitempty"`
	ReviewItemID        string              `json:"review_item_id,omitempty"`
	Message             string              `json:"message,omitempty"`
}

// BranchHandle is a staged overlay over a base namespace for isolated agent work.
type BranchHandle struct {
	base     *NamespaceHandle
	overlay  *NamespaceHandle
	branchID string
}

// Branch returns a staged branch overlay rooted at this namespace.
func (h *NamespaceHandle) Branch(branchID string) *BranchHandle {
	clean := strings.TrimSpace(branchID)
	if clean == "" {
		clean = "default"
	}
	overlayNS := BranchNamespace(h.cfg.ID, clean)
	return &BranchHandle{
		base:     h,
		overlay:  h.db.Namespace(overlayNS, h.cfg.Mode),
		branchID: clean,
	}
}

// Branch opens a staged branch overlay for baseNS and branchID.
func (db *DB) Branch(baseNS, branchID string, mode namespace.Mode) *BranchHandle {
	return db.Namespace(baseNS, mode).Branch(branchID)
}

// Write stages a claim inside the branch overlay without mutating the base namespace.
func (b *BranchHandle) Write(ctx context.Context, req WriteRequest) (WriteResult, error) {
	props := make(map[string]any, len(req.Properties)+2)
	for k, v := range req.Properties {
		props[k] = v
	}
	props["branch_id"] = b.branchID
	props["base_namespace"] = b.base.cfg.ID
	req.Properties = props
	return b.overlay.Write(ctx, req)
}

// Retrieve merges base namespace results with staged branch overrides.
func (b *BranchHandle) Retrieve(ctx context.Context, req RetrieveRequest) ([]Result, error) {
	baseRes, err := b.base.Retrieve(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("branch retrieve base: %w", err)
	}
	branchRes, err := b.overlay.Retrieve(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("branch retrieve overlay: %w", err)
	}

	merged := make([]Result, 0, len(baseRes)+len(branchRes))
	branchFingerprints := make(map[string]bool, len(branchRes))
	for _, r := range branchRes {
		if r.Node.Fingerprint != "" {
			branchFingerprints[r.Node.Fingerprint] = true
		}
		if r.RetrievalSource == "" {
			r.RetrievalSource = "branch"
		} else {
			r.RetrievalSource += "+branch"
		}
		merged = append(merged, r)
	}
	for _, r := range baseRes {
		if r.Node.Fingerprint != "" && branchFingerprints[r.Node.Fingerprint] {
			continue
		}
		merged = append(merged, r)
	}

	sort.Slice(merged, func(i, j int) bool {
		if merged[i].Score != merged[j].Score {
			return merged[i].Score > merged[j].Score
		}
		return merged[i].Node.ID.String() < merged[j].Node.ID.String()
	})
	if req.TopK > 0 && len(merged) > req.TopK {
		merged = merged[:req.TopK]
	}
	return merged, nil
}

// RetrieveBudgeted runs merged branch retrieval and packs results within MaxTokens.
func (b *BranchHandle) RetrieveBudgeted(ctx context.Context, req RetrieveRequest) (*BudgetedRetrieveResult, error) {
	budget := req.MaxTokens
	counter := req.TokenCounter
	req.MaxTokens = 0
	all, err := b.Retrieve(ctx, req)
	if err != nil {
		return nil, err
	}
	method := "char4_heuristic"
	if counter != nil {
		method = "custom"
	} else {
		counter = estimateTokens
	}
	if budget <= 0 {
		used := 0
		for _, r := range all {
			used += counter(resultTextForBudget(r.Node))
		}
		return &BudgetedRetrieveResult{
			Results:        all,
			TokenBudget:    0,
			TokensUsed:     used,
			CountingMethod: method,
		}, nil
	}
	packed := make([]Result, 0, len(all))
	used := 0
	omitted := 0
	for _, r := range all {
		cost := counter(resultTextForBudget(r.Node))
		if cost < 1 {
			cost = 1
		}
		if used+cost > budget {
			omitted++
			continue
		}
		packed = append(packed, r)
		used += cost
	}
	return &BudgetedRetrieveResult{
		Results:        packed,
		TokenBudget:    budget,
		TokensUsed:     used,
		CountingMethod: method,
		OmittedCount:   omitted,
		Truncated:      omitted > 0,
	}, nil
}

// Diff inspects staged branch nodes against the base namespace for conflicts and
// interference against established claims.
func (b *BranchHandle) Diff(ctx context.Context) (*BranchDiff, error) {
	now := time.Now()
	staged, err := b.base.db.graph.ValidAt(ctx, b.overlay.cfg.ID, now, nil)
	if err != nil {
		return nil, fmt.Errorf("branch diff staged: %w", err)
	}
	baseNodes, err := b.base.db.graph.ValidAt(ctx, b.base.cfg.ID, now, nil)
	if err != nil {
		return nil, fmt.Errorf("branch diff base: %w", err)
	}

	endorsements, err := b.Endorsements(ctx)
	if err != nil {
		return nil, fmt.Errorf("branch diff endorsements: %w", err)
	}

	diff := &BranchDiff{
		BaseNamespace:       b.base.cfg.ID,
		BranchID:            b.branchID,
		BranchNamespace:     b.overlay.cfg.ID,
		StagedCount:         len(staged),
		StagedNodes:         staged,
		Conflicts:           []BranchConflict{},
		InterferenceBlocked: []BranchConflict{},
		Endorsements:        endorsements,
	}

	for _, bn := range staged {
		bText := strings.TrimSpace(core.NodeText(bn))
		for _, baseNode := range baseNodes {
			conflict, reason, sim := detectBranchConflict(bn, baseNode, bText)
			if !conflict {
				continue
			}
			// Interference protection: low-confidence speculative branch claim cannot
			// overwrite an established high-confidence base claim.
			interference := bn.Confidence < 0.55 && baseNode.Confidence >= 0.80
			item := BranchConflict{
				BranchNodeID:    bn.ID,
				BranchContent:   bText,
				BranchConf:      bn.Confidence,
				BaseNodeID:      baseNode.ID,
				BaseContent:     strings.TrimSpace(core.NodeText(baseNode)),
				BaseConf:        baseNode.Confidence,
				Reason:          reason,
				Similarity:      sim,
				InterferenceHit: interference,
			}
			diff.Conflicts = append(diff.Conflicts, item)
			if interference {
				diff.InterferenceBlocked = append(diff.InterferenceBlocked, item)
			}
		}
	}
	return diff, nil
}

func detectBranchConflict(branchNode, baseNode core.Node, bText string) (bool, string, float64) {
	baseText := strings.TrimSpace(core.NodeText(baseNode))
	if bText == "" || baseText == "" {
		return false, "", 0
	}
	if strings.EqualFold(bText, baseText) {
		return false, "", 1.0
	}

	var sim float64
	if len(branchNode.Vector) > 0 && len(branchNode.Vector) == len(baseNode.Vector) {
		sim = core.CosineSimilarity(branchNode.Vector, baseNode.Vector)
	}

	// Check negation/antonym opposition on overlapping topic terms or high vector similarity.
	if hasTopicOverlap(bText, baseText) || sim >= 0.80 {
		if hasPolarityOpposition(bText, baseText) {
			return true, "opposing claim polarity on overlapping topic", sim
		}
		if sim >= 0.88 && !strings.EqualFold(bText, baseText) {
			return true, "high-similarity divergent claim in base namespace", sim
		}
	}
	return false, "", sim
}

func hasTopicOverlap(a, b string) bool {
	ta := store.LexicalTerms(a)
	tb := store.LexicalTerms(b)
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

func hasPolarityOpposition(a, b string) bool {
	negWords := []string{"not", "never", "no", "disabled", "deprecated", "forbidden", "blocked", "false"}
	hasNeg := func(s string) bool {
		for _, tok := range store.LexicalTerms(s) {
			for _, nw := range negWords {
				if tok == nw {
					return true
				}
			}
		}
		return false
	}
	if hasNeg(a) != hasNeg(b) {
		return true
	}
	pairs := [][2]string{
		{"blue-green", "canary"},
		{"enabled", "disabled"},
		{"allow", "deny"},
		{"required", "optional"},
		{"true", "false"},
		{"sync", "async"},
	}
	la, lb := strings.ToLower(a), strings.ToLower(b)
	for _, p := range pairs {
		if (strings.Contains(la, p[0]) && strings.Contains(lb, p[1])) ||
			(strings.Contains(la, p[1]) && strings.Contains(lb, p[0])) {
			return true
		}
	}
	return false
}

func (b *BranchHandle) endorsementKVKey() string {
	return fmt.Sprintf("branch:endorsements:%s:%s", b.base.cfg.ID, b.branchID)
}

// Endorsements returns all distinct agent endorsements recorded for this branch.
func (b *BranchHandle) Endorsements(ctx context.Context) ([]BranchEndorsement, error) {
	if b.base.db.kv == nil {
		return []BranchEndorsement{}, nil
	}
	raw, err := b.base.db.kv.Get(ctx, b.endorsementKVKey())
	if err != nil || len(raw) == 0 {
		return []BranchEndorsement{}, err
	}
	var out []BranchEndorsement
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("branch endorsements decode: %w", err)
	}
	if out == nil {
		return []BranchEndorsement{}, nil
	}
	return out, nil
}

// Endorse records or updates an agent's approval for promoting this branch.
// Repeated endorsements from the same agentID replace its entry without inflating quorum.
func (b *BranchHandle) Endorse(ctx context.Context, agentID, note string) ([]BranchEndorsement, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return nil, fmt.Errorf("branch endorse: agent_id is required")
	}
	release, err := b.base.acquireCoordinationLease(ctx, "branch-endorse", b.branchID)
	if err != nil {
		return nil, err
	}
	defer release()

	existing, err := b.Endorsements(ctx)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	entry := BranchEndorsement{
		AgentID:    agentID,
		Note:       strings.TrimSpace(note),
		EndorsedAt: now,
	}
	updated := false
	for i := range existing {
		if existing[i].AgentID == agentID {
			existing[i] = entry
			updated = true
			break
		}
	}
	if !updated {
		existing = append(existing, entry)
	}
	sort.Slice(existing, func(i, j int) bool {
		return existing[i].AgentID < existing[j].AgentID
	})
	if b.base.db.kv != nil {
		raw, err := json.Marshal(existing)
		if err != nil {
			return nil, fmt.Errorf("branch endorse marshal: %w", err)
		}
		if err := b.base.db.kv.Set(ctx, b.endorsementKVKey(), raw, 0); err != nil {
			return nil, fmt.Errorf("branch endorse persist: %w", err)
		}
	}
	payload, _ := json.Marshal(map[string]any{
		"branch_id":         b.branchID,
		"agent_id":          agentID,
		"note":              entry.Note,
		"endorsement_count": len(existing),
	})
	_ = store.AppendChainedEvent(ctx, b.base.db.log, store.Event{
		ID:        uuid.New(),
		Namespace: b.base.cfg.ID,
		Type:      store.EventType("branch_endorsed"),
		Payload:   payload,
		TxTime:    now,
	})
	return existing, nil
}

func (b *BranchHandle) clearEndorsements(ctx context.Context) {
	if b.base.db.kv != nil {
		_ = b.base.db.kv.Delete(ctx, b.endorsementKVKey())
	}
}

func (b *BranchHandle) recordBlockedPromotionReview(ctx context.Context, reason string, interferenceCount, conflictCount, endorsementCount, requiredQuorum int, staged []core.Node) string {
	reviewID := "branch_promote:" + b.branchID
	nodeIDs := make([]uuid.UUID, 0, len(staged))
	for _, n := range staged {
		nodeIDs = append(nodeIDs, n.ID)
	}
	now := time.Now().UTC()
	payload, _ := json.Marshal(map[string]any{
		"review_id":          reviewID,
		"branch_id":          b.branchID,
		"reason":             reason,
		"interference_count": interferenceCount,
		"conflict_count":     conflictCount,
		"endorsement_count":  endorsementCount,
		"required_quorum":    requiredQuorum,
		"node_ids":           nodeIDs,
	})
	_ = store.AppendChainedEvent(ctx, b.base.db.log, store.Event{
		ID:        uuid.New(),
		Namespace: b.base.cfg.ID,
		Type:      store.EventType("branch_promotion_blocked"),
		Payload:   payload,
		TxTime:    now,
	})
	return reviewID
}

// Promote atomically checks quorum, conflicts, and interference and promotes all staged branch
// claims into the base namespace, recording a chained audit event and cleaning up the branch.
func (b *BranchHandle) Promote(ctx context.Context, opts BranchPromoteOptions) (*BranchPromotionResult, error) {
	release, err := b.base.acquireCoordinationLease(ctx, "branch-promote", b.branchID)
	if err != nil {
		return nil, err
	}
	defer release()

	diff, err := b.Diff(ctx)
	if err != nil {
		return nil, err
	}
	res := &BranchPromotionResult{
		BaseNamespace:       b.base.cfg.ID,
		BranchID:            b.branchID,
		Conflicts:           diff.Conflicts,
		InterferenceBlocked: diff.InterferenceBlocked,
		EndorsementCount:    len(diff.Endorsements),
		RequiredQuorum:      opts.RequiredQuorum,
		Endorsements:        diff.Endorsements,
	}

	if opts.RequiredQuorum > 0 && len(diff.Endorsements) < opts.RequiredQuorum {
		res.Promoted = false
		res.Message = fmt.Sprintf("promotion blocked: %d of %d required agent endorsement(s) collected", len(diff.Endorsements), opts.RequiredQuorum)
		if opts.QueueBlockedForReview {
			res.ReviewItemID = b.recordBlockedPromotionReview(ctx, res.Message, len(diff.InterferenceBlocked), len(diff.Conflicts), len(diff.Endorsements), opts.RequiredQuorum, diff.StagedNodes)
		}
		return res, nil
	}
	if len(diff.InterferenceBlocked) > 0 && !opts.AllowInterference {
		res.Promoted = false
		res.Message = fmt.Sprintf("promotion blocked by %d interference guard(s) protecting established claims", len(diff.InterferenceBlocked))
		if opts.QueueBlockedForReview {
			res.ReviewItemID = b.recordBlockedPromotionReview(ctx, res.Message, len(diff.InterferenceBlocked), len(diff.Conflicts), len(diff.Endorsements), opts.RequiredQuorum, diff.StagedNodes)
		}
		return res, nil
	}
	if len(diff.Conflicts) > 0 && !opts.AllowConflicts {
		res.Promoted = false
		res.Message = fmt.Sprintf("promotion blocked by %d unresolved conflict(s) with base namespace", len(diff.Conflicts))
		if opts.QueueBlockedForReview {
			res.ReviewItemID = b.recordBlockedPromotionReview(ctx, res.Message, len(diff.InterferenceBlocked), len(diff.Conflicts), len(diff.Endorsements), opts.RequiredQuorum, diff.StagedNodes)
		}
		return res, nil
	}

	now := time.Now().UTC()
	for _, bn := range diff.StagedNodes {
		sourceID, _ := bn.Properties["source_id"].(string)
		if sourceID == "" {
			sourceID = "branch:" + b.branchID
		}
		props := make(map[string]any, len(bn.Properties)+3)
		for k, v := range bn.Properties {
			props[k] = v
		}
		props["promoted_from_branch"] = b.branchID
		props["promoted_at"] = now.Format(time.RFC3339)
		if opts.Actor != "" {
			props["promoted_by"] = opts.Actor
		}

		wr, err := b.base.Write(ctx, WriteRequest{
			Content:       core.NodeText(bn),
			SourceID:      sourceID,
			Labels:        bn.Labels,
			Properties:    props,
			Vector:        bn.Vector,
			ModelID:       bn.ModelID,
			Confidence:    bn.Confidence,
			EpistemicType: bn.EpistemicType,
			ValidFrom:     bn.ValidFrom,
			ValidUntil:    bn.ValidUntil,
			SkipDedup:     true,
		})
		if err != nil {
			return nil, fmt.Errorf("promote branch node %s: %w", bn.ID, err)
		}
		if wr.Admitted {
			res.PromotedCount++
			res.PromotedNodeIDs = append(res.PromotedNodeIDs, wr.NodeID)
		}
		_ = b.base.db.graph.RetractNode(ctx, b.overlay.cfg.ID, bn.ID, "promoted to "+b.base.cfg.ID, now)
	}

	b.clearEndorsements(ctx)
	payload, _ := json.Marshal(map[string]any{
		"branch_id":         b.branchID,
		"actor":             opts.Actor,
		"reason":            opts.Reason,
		"promoted_count":    res.PromotedCount,
		"endorsement_count": len(diff.Endorsements),
		"required_quorum":   opts.RequiredQuorum,
		"source_id":         "branch:" + b.branchID,
	})
	_ = store.AppendChainedEvent(ctx, b.base.db.log, store.Event{
		ID:        uuid.New(),
		Namespace: b.base.cfg.ID,
		Type:      store.EventType("branch_promoted"),
		Payload:   payload,
		TxTime:    now,
	})

	// Ensure ingest import stays aligned if future detector extensions are wired.
	_ = ingest.ConflictDetector{}

	res.Promoted = true
	res.Message = fmt.Sprintf("promoted %d claim(s) from branch %q into %q", res.PromotedCount, b.branchID, b.base.cfg.ID)
	return res, nil
}

// Discard retracts all staged claims in the branch overlay without touching base.
func (b *BranchHandle) Discard(ctx context.Context, reason string) (int, error) {
	now := time.Now().UTC()
	staged, err := b.base.db.graph.ValidAt(ctx, b.overlay.cfg.ID, now, nil)
	if err != nil {
		return 0, err
	}
	if strings.TrimSpace(reason) == "" {
		reason = "branch discarded"
	}
	for _, n := range staged {
		if err := b.base.db.graph.RetractNode(ctx, b.overlay.cfg.ID, n.ID, reason, now); err != nil {
			return 0, err
		}
	}
	b.clearEndorsements(ctx)
	payload, _ := json.Marshal(map[string]any{
		"branch_id":       b.branchID,
		"discarded_count": len(staged),
		"reason":          reason,
	})
	_ = store.AppendChainedEvent(ctx, b.base.db.log, store.Event{
		ID:        uuid.New(),
		Namespace: b.base.cfg.ID,
		Type:      store.EventType("branch_discarded"),
		Payload:   payload,
		TxTime:    now,
	})
	return len(staged), nil
}
