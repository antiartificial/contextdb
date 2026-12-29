// Package mcp implements a native Model Context Protocol (MCP) JSON-RPC 2.0
// server exposing ContextDB epistemic memory tools over stdio or Streamable HTTP.
package mcp

import (
	"bufio"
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

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/pkg/client"
)

const protocolVersion = "2024-11-05"

// Backend abstracts embedded vs remote HTTP ContextDB execution for MCP tools.
type Backend interface {
	Remember(ctx context.Context, args rememberArgs) (any, error)
	Recall(ctx context.Context, args recallArgs) (any, error)
	Contradictions(ctx context.Context, ns string) (any, error)
	Retract(ctx context.Context, args retractArgs) (any, error)
	ExplainRank(ctx context.Context, args explainRankArgs) (any, error)
	Feedback(ctx context.Context, args feedbackArgs) (any, error)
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
	Action    string `json:"action"` // validate, refute, useful, stale
	SourceID  string `json:"source_id,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// ─── Embedded Backend ────────────────────────────────────────────────────────

type embeddedBackend struct {
	db *client.DB
}

// NewEmbeddedBackend executes MCP tool calls directly against an in-process DB.
func NewEmbeddedBackend(db *client.DB) Backend {
	return &embeddedBackend{db: db}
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
	ns := b.db.Namespace(args.Namespace, resolveMode(args.Mode))
	return ns.Write(ctx, req)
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
	ns := b.db.Namespace(args.Namespace, resolveMode(args.Mode))
	return ns.ExplainRank(ctx, client.ExplainRankRequest{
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
	if resp.StatusCode >= 400 {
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
		"mode":       args.Mode,
		"content":    args.Content,
		"source_id":  args.SourceID,
		"confidence": args.Confidence,
		"labels":     args.Labels,
		"dedup":      args.Dedup,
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
		"mode":               args.Mode,
		"text":               args.Text,
		"top_k":              topK,
		"max_tokens":         args.MaxTokens,
		"labels":             args.Labels,
		"include_source_ids": args.IncludeSources,
		"exclude_source_ids": args.ExcludeSources,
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
		"reason":    args.Reason,
		"max_depth": args.MaxDepth,
	})
}

func (b *httpBackend) ExplainRank(ctx context.Context, args explainRankArgs) (any, error) {
	if strings.TrimSpace(args.Namespace) == "" || strings.TrimSpace(args.HigherNodeID) == "" || strings.TrimSpace(args.LowerNodeID) == "" {
		return nil, fmt.Errorf("namespace, higher_node_id, and lower_node_id are required")
	}
	return b.doJSON(ctx, http.MethodPost, "/v1/namespaces/"+url.PathEscape(args.Namespace)+"/rank/explain", map[string]any{
		"mode":          args.Mode,
		"node_id":       args.HigherNodeID,
		"other_node_id": args.LowerNodeID,
		"text":          args.Text,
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
	return b.doJSON(ctx, http.MethodPost, path, map[string]any{
		"source_id": args.SourceID,
		"reason":    args.Reason,
	})
}

// ─── MCP JSON-RPC 2.0 Server ─────────────────────────────────────────────────

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Server handles MCP JSON-RPC 2.0 messages over stdio or HTTP.
type Server struct {
	backend Backend
}

// NewServer creates an MCP server backed by backend.
func NewServer(backend Backend) *Server {
	return &Server{backend: backend}
}

func toolDefinitions() []toolDefinition {
	return []toolDefinition{
		{
			Name:        "remember",
			Description: "Store a claim or memory with source credibility tracking, confidence, labels, and optional bi-temporal validity.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "content"},
				"properties": map[string]any{
					"namespace":  map[string]any{"type": "string", "description": "Target namespace name"},
					"mode":       map[string]any{"type": "string", "enum": []string{"general", "belief_system", "agent_memory", "procedural"}},
					"content":    map[string]any{"type": "string", "description": "Claim or memory text"},
					"source_id":  map[string]any{"type": "string", "description": "Originating source identifier (default: mcp-agent)"},
					"confidence": map[string]any{"type": "number", "minimum": 0, "maximum": 1},
					"labels":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"valid_from": map[string]any{"type": "string", "description": "RFC3339 timestamp when the claim became valid"},
					"dedup":      map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "recall",
			Description: "Retrieve relevant memories using hybrid lexical/vector/graph scoring with optional max_tokens context budget and counterfactual source filters.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "text"},
				"properties": map[string]any{
					"namespace":       map[string]any{"type": "string"},
					"mode":            map[string]any{"type": "string", "enum": []string{"general", "belief_system", "agent_memory", "procedural"}},
					"text":            map[string]any{"type": "string", "description": "Natural-language or keyword search query"},
					"top_k":           map[string]any{"type": "integer", "minimum": 1, "maximum": 100},
					"max_tokens":      map[string]any{"type": "integer", "minimum": 1, "description": "Pack results within this token budget"},
					"labels":          map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"as_of":           map[string]any{"type": "string", "description": "RFC3339 historical point-in-time query anchor"},
					"include_sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					"exclude_sources": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				},
			},
		},
		{
			Name:        "contradictions",
			Description: "Compute a structured belief diff listing conflicting claims, supporting evidence chains, and credibility gaps in a namespace.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "retract",
			Description: "Non-destructively retract a claim and cascade through derived_from dependents while preserving audit history.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "node_id"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
					"node_id":   map[string]any{"type": "string", "description": "UUID of the claim to retract"},
					"reason":    map[string]any{"type": "string"},
					"max_depth": map[string]any{"type": "integer", "minimum": 1, "maximum": 50},
				},
			},
		},
		{
			Name:        "explain_rank",
			Description: "Compare two claims and explain which score components (similarity, confidence, recency, utility) and graph evidence made one rank higher.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "higher_node_id", "lower_node_id"},
				"properties": map[string]any{
					"namespace":      map[string]any{"type": "string"},
					"mode":           map[string]any{"type": "string"},
					"higher_node_id": map[string]any{"type": "string"},
					"lower_node_id":  map[string]any{"type": "string"},
					"text":           map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "feedback",
			Description: "Record epistemic or utility feedback (validate, refute, useful, stale) on a claim, updating source credibility and recall metadata.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"namespace", "node_id", "action"},
				"properties": map[string]any{
					"namespace": map[string]any{"type": "string"},
					"mode":      map[string]any{"type": "string"},
					"node_id":   map[string]any{"type": "string"},
					"action":    map[string]any{"type": "string", "enum": []string{"validate", "refute", "useful", "stale"}},
					"source_id": map[string]any{"type": "string"},
					"reason":    map[string]any{"type": "string"},
				},
			},
		},
	}
}

// HandleMessage processes a single JSON-RPC 2.0 request and returns nil for notifications.
func (s *Server) HandleMessage(ctx context.Context, raw []byte) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error: " + err.Error()}}
	}
	if req.Method == "" {
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32600, Message: "invalid request: missing method"}}
	}
	isNotification := len(req.ID) == 0 || string(bytes.TrimSpace(req.ID)) == "null"

	switch req.Method {
	case "initialize":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protocolVersion,
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo": map[string]any{
					"name":    "contextdb",
					"version": buildinfo.Version,
				},
			},
		}
	case "notifications/initialized":
		if isNotification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "ping":
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{}}
	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": toolDefinitions()},
		}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}}
		}
		res, err := s.callTool(ctx, params.Name, params.Arguments)
		if err != nil {
			return &rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"content": []map[string]any{{"type": "text", "text": err.Error()}},
					"isError": true,
				},
			}
		}
		pretty, _ := json.MarshalIndent(res, "", "  ")
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{{"type": "text", "text": string(pretty)}},
				"isError": false,
			},
		}
	default:
		if isNotification {
			return nil
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found: " + req.Method}}
	}
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(rawArgs)) == 0 {
		rawArgs = []byte("{}")
	}
	switch name {
	case "remember":
		var a rememberArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid remember arguments: %w", err)
		}
		return s.backend.Remember(ctx, a)
	case "recall":
		var a recallArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid recall arguments: %w", err)
		}
		return s.backend.Recall(ctx, a)
	case "contradictions":
		var a struct {
			Namespace string `json:"namespace"`
		}
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid contradictions arguments: %w", err)
		}
		return s.backend.Contradictions(ctx, a.Namespace)
	case "retract":
		var a retractArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid retract arguments: %w", err)
		}
		return s.backend.Retract(ctx, a)
	case "explain_rank":
		var a explainRankArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid explain_rank arguments: %w", err)
		}
		return s.backend.ExplainRank(ctx, a)
	case "feedback":
		var a feedbackArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid feedback arguments: %w", err)
		}
		return s.backend.Feedback(ctx, a)
	default:
		return nil, fmt.Errorf("unknown tool %q", name)
	}
}

// ServeStdio serves line-delimited JSON-RPC 2.0 MCP requests from r to w.
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	enc := json.NewEncoder(w)

	for scanner.Scan() {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		resp := s.HandleMessage(ctx, line)
		if resp == nil {
			continue
		}
		if err := enc.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

// HTTPHandler returns a Streamable HTTP handler exposing POST /mcp and GET /healthz.
func (s *Server) HTTPHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("POST /mcp", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			http.Error(w, "read body failed", http.StatusBadRequest)
			return
		}
		resp := s.HandleMessage(r.Context(), raw)
		if resp == nil {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	})
	return mux
}
