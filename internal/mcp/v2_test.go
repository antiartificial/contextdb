package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/pkg/client"
)

func TestMCPv2ResourcesPromptsBranchesAndVirtualViews(t *testing.T) {
	ctx := context.Background()
	db, err := client.Open(client.Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	srv := NewServer(NewEmbeddedBackend(db))

	call := func(method string, params any) map[string]any {
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		resp := srv.HandleMessage(ctx, raw)
		if resp == nil || resp.Error != nil {
			t.Fatalf("method %s failed: %+v", method, resp)
		}
		b, _ := json.Marshal(resp.Result)
		var out map[string]any
		_ = json.Unmarshal(b, &out)
		return out
	}

	// 1. Initialize advertises 2025-03-26 + resources + prompts.
	initRes := call("initialize", map[string]any{})
	if initRes["protocolVersion"] != "2025-03-26" {
		t.Fatalf("expected 2025-03-26, got %v", initRes["protocolVersion"])
	}

	// 2. Branch workflow via MCP tools (write, endorse x2, promote).
	call("tools/call", map[string]any{
		"name": "branch_write",
		"arguments": map[string]any{
			"namespace": "ops", "branch_id": "rel-2", "content": "Blue-green cutover verified", "source_id": "agent-1", "confidence": 0.9,
		},
	})
	call("tools/call", map[string]any{
		"name": "branch_endorse",
		"arguments": map[string]any{"namespace": "ops", "branch_id": "rel-2", "agent_id": "agent-1"},
	})
	call("tools/call", map[string]any{
		"name": "branch_endorse",
		"arguments": map[string]any{"namespace": "ops", "branch_id": "rel-2", "agent_id": "agent-2"},
	})
	prom := call("tools/call", map[string]any{
		"name": "branch_promote",
		"arguments": map[string]any{"namespace": "ops", "branch_id": "rel-2", "required_quorum": 2},
	})
	if prom["isError"] == true {
		t.Fatalf("branch_promote failed: %+v", prom)
	}

	// 3. Resources templates & read contextdb://ops/beliefs.
	tpls := call("resources/templates/list", nil)
	if len(tpls["resourceTemplates"].([]any)) < 3 {
		t.Fatalf("expected 3 resource templates, got %+v", tpls)
	}
	resRead := call("resources/read", map[string]any{"uri": "contextdb://ops/beliefs"})
	rawContents, _ := json.Marshal(resRead)
	if !strings.Contains(string(rawContents), "Blue-green cutover verified") {
		t.Fatalf("expected promoted belief in resource read: %s", rawContents)
	}

	// 4. Prompts list & get.
	pr := call("prompts/get", map[string]any{"name": "pre_deploy_belief_check", "arguments": map[string]string{"namespace": "ops", "topic": "cutover"}})
	if len(pr["messages"].([]any)) != 1 {
		t.Fatalf("expected prompt message, got %+v", pr)
	}

	// 5. Weighted virtual view recall tool.
	vr := call("tools/call", map[string]any{
		"name": "recall_view",
		"arguments": map[string]any{
			"layers": []map[string]any{{"namespace": "ops", "weight": 1.5}},
			"text":   "cutover",
			"top_k":  3,
		},
	})
	if vr["isError"] == true {
		t.Fatalf("recall_view failed: %+v", vr)
	}
}
