---
title: MCP Server
---

# Model Context Protocol (MCP) Server

ContextDB ships a native MCP JSON-RPC 2.0 server (`contextdb mcp serve`) so coding agents and AI assistants can store, recall, verify, explain, and retract epistemic memories directly over `stdio` or Streamable HTTP.

## Exposed Tools

| Tool | Purpose |
|:-----|:--------|
| `remember` | Write a claim with `source_id`, `confidence`, `labels`, and optional `valid_from` |
| `recall` | Hybrid retrieval with `max_tokens` context packing and `include_sources` / `exclude_sources` |
| `contradictions` | Structured belief diff listing conflicting claims and evidence chains |
| `retract` | Non-destructive cascade retraction across `derived_from` dependents |
| `explain_rank` | Score component delta and graph evidence comparison between two claims |
| `feedback` | Record `validate`, `refute`, `useful`, or `stale` feedback updating source credibility |

## Running Locally (`stdio`, embedded BadgerDB)

```bash
contextdb mcp serve --data-dir ~/.contextdb/mcp
```

## Connecting to a Hosted ContextDB Server

```bash
contextdb mcp serve \
  --url https://contextdb.example.com \
  --token "$CONTEXTDB_TOKEN"
```

## Streamable HTTP Transport

```bash
contextdb mcp serve \
  --transport http \
  --addr 127.0.0.1:7703 \
  --data-dir ~/.contextdb/mcp \
  --auth-tokens '["acme:read,write,admin:secret"]'
```

## Client Configuration Snippets

### Claude Code / Cursor / Antigravity (`mcpServers`)

```json
{
  "mcpServers": {
    "contextdb": {
      "command": "contextdb",
      "args": ["mcp", "serve", "--data-dir", "/path/to/contextdb-data"]
    }
  }
}
```

### Codex (`~/.codex/config.toml`)

```toml
[mcp_servers.contextdb]
command = "contextdb"
args = ["mcp", "serve", "--data-dir", "/path/to/contextdb-data"]
```
