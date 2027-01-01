package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/pkg/client"
)

// Backend abstracts embedded vs remote HTTP ContextDB execution for MCP tools and resources.
type Backend interface {
	Remember(ctx context.Context, args rememberArgs) (any, error)
	Recall(ctx context.Context, args recallArgs) (any, error)
	Contradictions(ctx context.Context, ns string) (any, error)
	Retract(ctx context.Context, args retractArgs) (any, error)
	ExplainRank(ctx context.Context, args explainRankArgs) (any, error)
	Feedback(ctx context.Context, args feedbackArgs) (any, error)
	BranchWrite(ctx context.Context, args branchWriteArgs) (any, error)
	BranchDiff(ctx context.Context, args branchRefArgs) (any, error)
	BranchEndorse(ctx context.Context, args branchEndorseArgs) (any, error)
	BranchPromote(ctx context.Context, args branchPromoteArgs) (any, error)
	RecallView(ctx context.Context, args recallViewArgs) (any, error)
	ReadResource(ctx context.Context, uri string) (any, error)
}

type rememberArgs struct {
	Namespace  string   `json:"namespace"`
	Mode       string   `json:"mode,omitempty"`
	Content    string   `json:"content"`
	SourceID   string   `json:"source_id"`
	Confidence float64  `json:"confidence,omitempty"`
	Labels     []string `json:"labels,omitempty"`
	ValidFrom  string   `json:"valid_from,omitempty"`
	Dedup      bool     `json:"dedup,omitempty"`
}

type recallArgs struct {
	Namespace      string   `json:"namespace"`
	Mode           string   `json:"mode,omitempty"`
	Text           string   `json:"text"`
	TopK           int      `json:"top_k,omitempty"`
	MaxTokens      int      `json:"max_tokens,omitempty"`
	Labels         []string `json:"labels,omitempty"`
	AsOf           string   `json:"as_of,omitempty"`
	IncludeSources []string `json:"include_sources,omitempty"`
	ExcludeSources []string `json:"exclude_sources,omitempty"`
}

type retractArgs struct {
	Namespace string `json:"namespace"`
	NodeID    string `json:"node_id"`
	Reason    string `json:"reason,omitempty"`
	MaxDepth  int    `json:"max_depth,omitempty"`
}

type explainRankArgs struct {
	Namespace    string `json:"namespace"`
	Mode         string `json:"mode,omitempty"`
	HigherNodeID string `json:"higher_node_id"`
	LowerNodeID  string `json:"lower_node_id"`
	Text         string `json:"text,omitempty"`
}

type feedbackArgs struct {
	Namespace string `json:"namespace"`
	Mode      string `json:"mode,omitempty"`
	NodeID    string `json:"node_id"`
	Action    string `json:"action"`
	SourceID  string `json:"source_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type branchWriteArgs struct {
	Namespace  string   `json:"namespace"`
	BranchID   string   `json:"branch_id"`
	Mode       string   `json:"mode,omitempty"`
	Content    string   `json:"content"`
	SourceID   string   `json:"source_id,omitempty"`
	Confidence float64  `json:"confidence,omitempty"`
	Labels     []string `json:"labels,omitempty"`
}

type branchRefArgs struct {
	Namespace string `json:"namespace"`
	BranchID  string `json:"branch_id"`
	Mode      string `json:"mode,omitempty"`
}

type branchEndorseArgs struct {
	Namespace string `json:"namespace"`
	BranchID  string `json:"branch_id"`
	AgentID   string `json:"agent_id"`
	Note      string `json:"note,omitempty"`
	Mode      string `json:"mode,omitempty"`
}

type branchPromoteArgs struct {
	Namespace             string `json:"namespace"`
	BranchID              string `json:"branch_id"`
	Mode                  string `json:"mode,omitempty"`
	RequiredQuorum        int    `json:"required_quorum,omitempty"`
	QueueBlockedForReview bool   `json:"queue_blocked_for_review,omitempty"`
	AllowConflicts        bool   `json:"allow_conflicts,omitempty"`
	AllowInterference     bool   `json:"allow_interference,omitempty"`
	Actor                 string `json:"actor,omitempty"`
	Reason                string `json:"reason,omitempty"`
}

type recallViewArgs struct {
	Layers    []client.ViewLayer `json:"layers"`
	Text      string             `json:"text"`
	TopK      int                `json:"top_k,omitempty"`
	MaxTokens int                `json:"max_tokens,omitempty"`
}

func resolveMode(m string) namespace.Mode {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "belief_system":
		return namespace.ModeBeliefSystem
	case "agent_memory":
		return namespace.ModeAgentMemory
	case "procedural":
		return namespace.ModeProcedural
	default:
		return namespace.ModeGeneral
	}
}

func parseContextDBURI(uri string) (ns string, kind string, err error) {
	if !strings.HasPrefix(uri, "contextdb://") {
		return "", "", fmt.Errorf("unsupported resource URI %q (expected contextdb://<ns>/<resource>)", uri)
	}
	trimmed := strings.TrimPrefix(uri, "contextdb://")
	parts := strings.SplitN(trimmed, "/", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("invalid resource URI %q", uri)
	}
	return parts[0], parts[1], nil
}

// ─── Embedded Backend ────────────────────────────────────────────────────────

type embeddedBackend struct {
	db *client.DB
}

// NewEmbeddedBackend executes MCP tool calls directly against an in-process DB.
func NewEmbeddedBackend(db *client.DB) Backend {
	return &embeddedBackend{db: db}
}

func (b *embeddedBackend) Remember(ctx context.Context, args rememberArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.Content) == "" {
		return nil, fmt.Errorf("namespace and content are required")
	}
	req := client.WriteRequest{
		Content:    args.Content,
		SourceID:   args.SourceID,
		Confidence: args.Confidence,
		Labels:     args.Labels,
		Dedup:      args.Dedup,
	}
	if req.SourceID == "" {
		req.SourceID = "mcp-agent"
	}
	if strings.TrimSpace(args.ValidFrom) != "" {
		t, err := time.Parse(time.RFC3339, args.ValidFrom)
		if err != nil {
			return nil, fmt.Errorf("invalid valid_from (expected RFC3339): %w", err)
		}
		req.ValidFrom = t
	}
	return b.db.Namespace(args.Namespace, resolveMode(args.Mode)).Write(ctx, req)
}

func (b *embeddedBackend) Recall(ctx context.Context, args recallArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.Text) == "" {
		return nil, fmt.Errorf("namespace and text are required")
	}
	topK := args.TopK
	if topK <= 0 {
		topK = 10
	}
	req := client.RetrieveRequest{
		Text:             args.Text,
		TopK:             topK,
		MaxTokens:        args.MaxTokens,
		Labels:           args.Labels,
		IncludeSourceIDs: args.IncludeSources,
		ExcludeSourceIDs: args.ExcludeSources,
	}
	if strings.TrimSpace(args.AsOf) != "" {
		t, err := time.Parse(time.RFC3339, args.AsOf)
		if err != nil {
			return nil, fmt.Errorf("invalid as_of (expected RFC3339): %w", err)
		}
		req.AsOf = t
		req.ValidAt = t
	}
	ns := b.db.Namespace(args.Namespace, resolveMode(args.Mode))
	if args.MaxTokens > 0 {
		return ns.RetrieveBudgeted(ctx, req)
	}
	results, err := ns.Retrieve(ctx, req)
	if err != nil {
		return nil, err
	}
	return map[string]any{"count": len(results), "results": results}, nil
}

func (b *embeddedBackend) Contradictions(ctx context.Context, ns string) (any, error) {
	if strings.TrimSpace(ns) == "" {
		return nil, fmt.Errorf("namespace is required")
	}
	graph, _, _, _ := b.db.Stores()
	return retrieval.ComputeBeliefDiff(ctx, graph, ns, nil)
}

func (b *embeddedBackend) Retract(ctx context.Context, args retractArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.NodeID) == "" {
		return nil, fmt.Errorf("namespace and node_id are required")
	}
	id, err := uuid.Parse(args.NodeID)
	if err != nil {
		return nil, fmt.Errorf("invalid node_id: %w", err)
	}
	graph, _, _, _ := b.db.Stores()
	return compact.NewBulkRetractor(graph).CascadeRetract(ctx, args.Namespace, id, args.Reason, args.MaxDepth)
}

func (b *embeddedBackend) ExplainRank(ctx context.Context, args explainRankArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.HigherNodeID) == "" || strings.TrimSpace(args.LowerNodeID) == "" {
		return nil, fmt.Errorf("namespace, higher_node_id, and lower_node_id are required")
	}
	idA, err := uuid.Parse(args.HigherNodeID)
	if err != nil {
		return nil, fmt.Errorf("invalid higher_node_id: %w", err)
	}
	idB, err := uuid.Parse(args.LowerNodeID)
	if err != nil {
		return nil, fmt.Errorf("invalid lower_node_id: %w", err)
	}
	return b.db.Namespace(args.Namespace, resolveMode(args.Mode)).ExplainRank(ctx, client.ExplainRankRequest{
		NodeID:      idA,
		OtherNodeID: idB,
		Text:        args.Text,
	})
}

func (b *embeddedBackend) Feedback(ctx context.Context, args feedbackArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.NodeID) == "" || strings.TrimSpace(args.Action) == "" {
		return nil, fmt.Errorf("namespace, node_id, and action are required")
	}
	id, err := uuid.Parse(args.NodeID)
	if err != nil {
		return nil, fmt.Errorf("invalid node_id: %w", err)
	}
	ns := b.db.Namespace(args.Namespace, resolveMode(args.Mode))
	switch strings.ToLower(strings.TrimSpace(args.Action)) {
	case "validate":
		return ns.ValidateClaim(ctx, id)
	case "refute":
		return ns.RefuteClaim(ctx, id, args.Reason)
	case "useful":
		return ns.MarkUseful(ctx, id, 5)
	case "stale":
		return ns.MarkStale(ctx, id, args.Reason)
	default:
		return nil, fmt.Errorf("unsupported feedback action %q (expected validate, refute, useful, or stale)", args.Action)
	}
}

func (b *embeddedBackend) BranchWrite(ctx context.Context, args branchWriteArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.BranchID) == "" || strings.TrimSpace(args.Content) == "" {
		return nil, fmt.Errorf("namespace, branch_id, and content are required")
	}
	src := args.SourceID
	if src == "" {
		src = "mcp-agent"
	}
	return b.db.Branch(args.Namespace, args.BranchID, resolveMode(args.Mode)).Write(ctx, client.WriteRequest{
		Content:    args.Content,
		SourceID:   src,
		Confidence: args.Confidence,
		Labels:     args.Labels,
	})
}

func (b *embeddedBackend) BranchDiff(ctx context.Context, args branchRefArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.BranchID) == "" {
		return nil, fmt.Errorf("namespace and branch_id are required")
	}
	return b.db.Branch(args.Namespace, args.BranchID, resolveMode(args.Mode)).Diff(ctx)
}

func (b *embeddedBackend) BranchEndorse(ctx context.Context, args branchEndorseArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.BranchID) == "" || strings.TrimSpace(args.AgentID) == "" {
		return nil, fmt.Errorf("namespace, branch_id, and agent_id are required")
	}
	endorsements, err := b.db.Branch(args.Namespace, args.BranchID, resolveMode(args.Mode)).Endorse(ctx, args.AgentID, args.Note)
	if err != nil {
		return nil, err
	}
	return map[string]any{"branch_id": args.BranchID, "endorsement_count": len(endorsements), "endorsements": endorsements}, nil
}

func (b *embeddedBackend) BranchPromote(ctx context.Context, args branchPromoteArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.BranchID) == "" {
		return nil, fmt.Errorf("namespace and branch_id are required")
	}
	return b.db.Branch(args.Namespace, args.BranchID, resolveMode(args.Mode)).Promote(ctx, client.BranchPromoteOptions{
		AllowConflicts:        args.AllowConflicts,
		AllowInterference:     args.AllowInterference,
		RequiredQuorum:        args.RequiredQuorum,
		QueueBlockedForReview: args.QueueBlockedForReview,
		Actor:                 args.Actor,
		Reason:                args.Reason,
	})
}

func (b *embeddedBackend) RecallView(ctx context.Context, args recallViewArgs) (any, error) {
	if len(args.Layers) == 0 || strings.TrimSpace(args.Text) == "" {
		return nil, fmt.Errorf("layers and text are required")
	}
	topK := args.TopK
	if topK <= 0 {
		topK = 10
	}
	req := client.RetrieveRequest{Text: args.Text, TopK: topK, MaxTokens: args.MaxTokens}
	view := b.db.View(args.Layers...)
	if args.MaxTokens > 0 {
		return view.RetrieveBudgeted(ctx, req)
	}
	results, err := view.Retrieve(ctx, req)
	if err != nil {
		return nil, err
	}
	return map[string]any{"count": len(results), "results": results}, nil
}

func (b *embeddedBackend) ReadResource(ctx context.Context, uri string) (any, error) {
	ns, kind, err := parseContextDBURI(uri)
	if err != nil {
		return nil, err
	}
	graph, _, _, _ := b.db.Stores()
	switch kind {
	case "beliefs":
		nodes, err := graph.ValidAt(ctx, ns, time.Now().UTC(), nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"namespace": ns, "count": len(nodes), "nodes": nodes}, nil
	case "conflicts":
		return retrieval.ComputeBeliefDiff(ctx, graph, ns, nil)
	case "review-queue":
		items, err := b.db.Namespace(ns, namespace.ModeBeliefSystem).ReviewQueue(ctx, client.ReviewQueueRequest{Limit: 50})
		if err != nil {
			return nil, err
		}
		return map[string]any{"namespace": ns, "count": len(items), "items": items}, nil
	default:
		return nil, fmt.Errorf("unknown resource type %q (expected beliefs, conflicts, or review-queue)", kind)
	}
}

// ─── Remote HTTP Backend ─────────────────────────────────────────────────────

type httpBackend struct {
	baseURL string
	token   string
	client  *http.Client
}

// NewHTTPBackend forwards MCP tool calls to a running ContextDB REST server.
func NewHTTPBackend(baseURL, token string, httpClient *http.Client) Backend {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &httpBackend{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   strings.TrimSpace(token),
		client:  httpClient,
	}
}

func (b *httpBackend) doJSON(ctx context.Context, method, path string, body any) (any, error) {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, b.baseURL+path, r)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if b.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusConflict {
		return nil, fmt.Errorf("contextdb HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(rawResp)))
	}
	var out any
	if err := json.Unmarshal(rawResp, &out); err != nil {
		return string(rawResp), nil
	}
	return out, nil
}

func (b *httpBackend) Remember(ctx context.Context, args rememberArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.Content) == "" {
		return nil, fmt.Errorf("namespace and content are required")
	}
	payload := map[string]any{
		"mode": args.Mode, "content": args.Content, "source_id": args.SourceID,
		"confidence": args.Confidence, "labels": args.Labels, "dedup": args.Dedup,
	}
	if payload["source_id"] == "" {
		payload["source_id"] = "mcp-agent"
	}
	if args.ValidFrom != "" {
		payload["valid_from"] = args.ValidFrom
	}
	return b.doJSON(ctx, http.MethodPost, "/v1/namespaces/"+url.PathEscape(args.Namespace)+"/write", payload)
}

func (b *httpBackend) Recall(ctx context.Context, args recallArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.Text) == "" {
		return nil, fmt.Errorf("namespace and text are required")
	}
	topK := args.TopK
	if topK <= 0 {
		topK = 10
	}
	payload := map[string]any{
		"mode": args.Mode, "text": args.Text, "top_k": topK, "max_tokens": args.MaxTokens,
		"labels": args.Labels, "include_source_ids": args.IncludeSources, "exclude_source_ids": args.ExcludeSources,
	}
	if args.AsOf != "" {
		payload["as_of"] = args.AsOf
		payload["valid_at"] = args.AsOf
	}
	return b.doJSON(ctx, http.MethodPost, "/v1/namespaces/"+url.PathEscape(args.Namespace)+"/retrieve", payload)
}

func (b *httpBackend) Contradictions(ctx context.Context, ns string) (any, error) {
	if strings.TrimSpace(ns) == "" {
		return nil, fmt.Errorf("namespace is required")
	}
	return b.doJSON(ctx, http.MethodGet, "/v1/namespaces/"+url.PathEscape(ns)+"/belief-diff", nil)
}

func (b *httpBackend) Retract(ctx context.Context, args retractArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.NodeID) == "" {
		return nil, fmt.Errorf("namespace and node_id are required")
	}
	return b.doJSON(ctx, http.MethodPost, "/v1/namespaces/"+url.PathEscape(args.Namespace)+"/nodes/"+url.PathEscape(args.NodeID)+"/retract", map[string]any{
		"reason": args.Reason, "max_depth": args.MaxDepth,
	})
}

func (b *httpBackend) ExplainRank(ctx context.Context, args explainRankArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.HigherNodeID) == "" || strings.TrimSpace(args.LowerNodeID) == "" {
		return nil, fmt.Errorf("namespace, higher_node_id, and lower_node_id are required")
	}
	return b.doJSON(ctx, http.MethodPost, "/v1/namespaces/"+url.PathEscape(args.Namespace)+"/rank/explain", map[string]any{
		"mode": args.Mode, "node_id": args.HigherNodeID, "other_node_id": args.LowerNodeID, "text": args.Text,
	})
}

func (b *httpBackend) Feedback(ctx context.Context, args feedbackArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.NodeID) == "" || strings.TrimSpace(args.Action) == "" {
		return nil, fmt.Errorf("namespace, node_id, and action are required")
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "validate", "refute", "useful", "stale":
	default:
		return nil, fmt.Errorf("unsupported feedback action %q", args.Action)
	}
	path := fmt.Sprintf("/v1/namespaces/%s/nodes/%s/%s", url.PathEscape(args.Namespace), url.PathEscape(args.NodeID), action)
	return b.doJSON(ctx, http.MethodPost, path, map[string]any{"source_id": args.SourceID, "reason": args.Reason})
}

func (b *httpBackend) BranchWrite(ctx context.Context, args branchWriteArgs) (any, error) {
	src := args.SourceID
	if src == "" {
		src = "mcp-agent"
	}
	path := fmt.Sprintf("/v1/namespaces/%s/branches/%s/write", url.PathEscape(args.Namespace), url.PathEscape(args.BranchID))
	return b.doJSON(ctx, http.MethodPost, path, map[string]any{
		"mode": args.Mode, "content": args.Content, "source_id": src, "confidence": args.Confidence, "labels": args.Labels,
	})
}

func (b *httpBackend) BranchDiff(ctx context.Context, args branchRefArgs) (any, error) {
	path := fmt.Sprintf("/v1/namespaces/%s/branches/%s/diff", url.PathEscape(args.Namespace), url.PathEscape(args.BranchID))
	return b.doJSON(ctx, http.MethodGet, path, nil)
}

func (b *httpBackend) BranchEndorse(ctx context.Context, args branchEndorseArgs) (any, error) {
	path := fmt.Sprintf("/v1/namespaces/%s/branches/%s/endorse", url.PathEscape(args.Namespace), url.PathEscape(args.BranchID))
	return b.doJSON(ctx, http.MethodPost, path, map[string]any{"agent_id": args.AgentID, "note": args.Note, "mode": args.Mode})
}

func (b *httpBackend) BranchPromote(ctx context.Context, args branchPromoteArgs) (any, error) {
	path := fmt.Sprintf("/v1/namespaces/%s/branches/%s/promote", url.PathEscape(args.Namespace), url.PathEscape(args.BranchID))
	return b.doJSON(ctx, http.MethodPost, path, map[string]any{
		"allow_conflicts": args.AllowConflicts, "allow_interference": args.AllowInterference,
		"required_quorum": args.RequiredQuorum, "queue_blocked_for_review": args.QueueBlockedForReview,
		"actor": args.Actor, "reason": args.Reason,
	})
}

func (b *httpBackend) RecallView(ctx context.Context, args recallViewArgs) (any, error) {
	return b.doJSON(ctx, http.MethodPost, "/v1/views/retrieve", map[string]any{
		"layers": args.Layers, "text": args.Text, "top_k": args.TopK, "max_tokens": args.MaxTokens,
	})
}

func (b *httpBackend) ReadResource(ctx context.Context, uri string) (any, error) {
	ns, kind, err := parseContextDBURI(uri)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "conflicts":
		return b.doJSON(ctx, http.MethodGet, "/v1/namespaces/"+url.PathEscape(ns)+"/belief-diff", nil)
	case "review-queue":
		return b.doJSON(ctx, http.MethodGet, "/v1/namespaces/"+url.PathEscape(ns)+"/review/queue", nil)
	case "beliefs":
		return b.doJSON(ctx, http.MethodPost, "/v1/namespaces/"+url.PathEscape(ns)+"/retrieve", map[string]any{"text": "*", "top_k": 50})
	default:
		return nil, fmt.Errorf("unknown resource type %q", kind)
	}
}
