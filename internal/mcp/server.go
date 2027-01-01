// Package mcp implements a native Model Context Protocol (MCP) JSON-RPC 2.0
// server (protocol 2025-03-26) exposing ContextDB tools, resources, and prompts
// over stdio or Streamable HTTP.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/antiartificial/contextdb/internal/buildinfo"
)

const protocolVersion = "2025-03-26"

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

// Server handles MCP JSON-RPC 2.0 messages over stdio or HTTP.
type Server struct {
	backend Backend
}

// NewServer creates an MCP server backed by backend.
func NewServer(backend Backend) *Server {
	return &Server{backend: backend}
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
				"capabilities": map[string]any{
					"tools":     map[string]any{},
					"resources": map[string]any{"subscribe": false},
					"prompts":   map[string]any{},
				},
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
	case "resources/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"resources": []map[string]any{
					{"uri": "contextdb://default/beliefs", "name": "Default Beliefs", "mimeType": "application/json"},
					{"uri": "contextdb://default/conflicts", "name": "Default Conflicts", "mimeType": "application/json"},
					{"uri": "contextdb://default/review-queue", "name": "Default Review Queue", "mimeType": "application/json"},
				},
			},
		}
	case "resources/templates/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"resourceTemplates": resourceTemplates()},
		}
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil || params.URI == "" {
			return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "uri is required"}}
		}
		data, err := s.backend.ReadResource(ctx, params.URI)
		if err != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32002, Message: err.Error()}}
		}
		pretty, _ := json.MarshalIndent(data, "", "  ")
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"contents": []map[string]any{{
					"uri":      params.URI,
					"mimeType": "application/json",
					"text":     string(pretty),
				}},
			},
		}
	case "prompts/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"prompts": promptDefinitions()},
		}
	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params: " + err.Error()}}
		}
		res, err := renderPrompt(params.Name, params.Arguments)
		if err != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: err.Error()}}
		}
		return &rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: res}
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
	case "recall_view":
		var a recallViewArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid recall_view arguments: %w", err)
		}
		return s.backend.RecallView(ctx, a)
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
	case "branch_write":
		var a branchWriteArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid branch_write arguments: %w", err)
		}
		return s.backend.BranchWrite(ctx, a)
	case "branch_diff":
		var a branchRefArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid branch_diff arguments: %w", err)
		}
		return s.backend.BranchDiff(ctx, a)
	case "branch_endorse":
		var a branchEndorseArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid branch_endorse arguments: %w", err)
		}
		return s.backend.BranchEndorse(ctx, a)
	case "branch_promote":
		var a branchPromoteArgs
		if err := json.Unmarshal(rawArgs, &a); err != nil {
			return nil, fmt.Errorf("invalid branch_promote arguments: %w", err)
		}
		return s.backend.BranchPromote(ctx, a)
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
