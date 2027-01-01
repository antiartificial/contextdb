package mcp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/internal/mcp"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestMCPStdioLifecycleAndAllTools(t *testing.T) {
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	srv := mcp.NewServer(mcp.NewEmbeddedBackend(db))

	// 1. Initialize + tools/list + remember x2 over stdio.
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"remember","arguments":{"namespace":"ops","content":"Blue-green rollout uses two identical clusters","source_id":"runbook","confidence":0.95}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"remember","arguments":{"namespace":"ops","content":"Blue-green rollout uses a single server","source_id":"rumor","confidence":0.3}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.ServeStdio(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatalf("ServeStdio: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 { // notification produces no response
		t.Fatalf("expected 4 JSON-RPC responses, got %d:\n%s", len(lines), out.String())
	}

	// Verify tools/list exposes all 6 tools.
	var listResp struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &listResp); err != nil {
		t.Fatalf("decode tools/list: %v", err)
	}
	if len(listResp.Result.Tools) != 11 {
		t.Fatalf("expected 11 MCP tools, got %d", len(listResp.Result.Tools))
	}

	// Extract both node IDs from remember responses.
	extractNodeID := func(line string) string {
		var r struct {
			Result struct {
				IsError bool `json:"isError"`
				Content []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil || r.Result.IsError || len(r.Result.Content) == 0 {
			t.Fatalf("unexpected tool response: %s", line)
		}
		var payload struct {
			NodeID string `json:"NodeID"`
		}
		if err := json.Unmarshal([]byte(r.Result.Content[0].Text), &payload); err != nil || payload.NodeID == "" {
			t.Fatalf("missing NodeID in %s", r.Result.Content[0].Text)
		}
		return payload.NodeID
	}
	idA := extractNodeID(lines[2])
	idB := extractNodeID(lines[3])

	// 2. Call recall(max_tokens), feedback, contradictions, explain_rank, retract.
	calls := []string{
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"recall","arguments":{"namespace":"ops","text":"blue-green rollout","top_k":5,"max_tokens":50}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"feedback","arguments":{"namespace":"ops","node_id":"` + idA + `","action":"validate","source_id":"runbook"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"contradictions","arguments":{"namespace":"ops"}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"explain_rank","arguments":{"namespace":"ops","higher_node_id":"` + idA + `","lower_node_id":"` + idB + `","text":"blue-green rollout"}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"retract","arguments":{"namespace":"ops","node_id":"` + idB + `","reason":"superseded"}}}`,
	}
	for _, c := range calls {
		resp := srv.HandleMessage(context.Background(), []byte(c))
		if resp == nil || resp.Error != nil {
			t.Fatalf("call %s failed: %+v", c, resp)
		}
		resMap, _ := resp.Result.(map[string]any)
		if isErr, _ := resMap["isError"].(bool); isErr {
			t.Fatalf("tool call returned isError=true: %+v", resMap)
		}
	}
}

func TestMCPHTTPTransportWithRemoteRESTAuth(t *testing.T) {
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	auth, err := server.NewTokenRegistry(`["acme:read,write,admin:secret-token"]`)
	if err != nil {
		t.Fatalf("NewTokenRegistry: %v", err)
	}
	restSrv := httptest.NewServer(auth.Middleware(server.TenantMiddleware(server.NewRESTServer(db).Handler())))
	defer restSrv.Close()

	// Valid token succeeds through HTTPBackend -> Streamable HTTP /mcp.
	goodMCP := mcp.NewServer(mcp.NewHTTPBackend(restSrv.URL, "acme:read,write,admin:secret-token", restSrv.Client()))
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"remember","arguments":{"namespace":"team","content":"Shipped MCP server","source_id":"eng"}}}`))
	w := httptest.NewRecorder()
	goodMCP.HTTPHandler().ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("POST /mcp status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), `"isError":true`) {
		t.Fatalf("expected successful authenticated remember, got: %s", w.Body.String())
	}

	// Bad token is rejected by ContextDB REST auth and surfaced as isError=true.
	badMCP := mcp.NewServer(mcp.NewHTTPBackend(restSrv.URL, "acme:read,write,admin:wrong", restSrv.Client()))
	reqBad := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"remember","arguments":{"namespace":"team","content":"Blocked","source_id":"eng"}}}`))
	wBad := httptest.NewRecorder()
	badMCP.HTTPHandler().ServeHTTP(wBad, reqBad)
	if !strings.Contains(wBad.Body.String(), `"isError":true`) {
		t.Fatalf("expected auth error on bad token, got: %s", wBad.Body.String())
	}
}
