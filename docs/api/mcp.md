---
title: MCP Server
---

# Model Context Protocol (MCP) Server

ContextDB ships a native MCP JSON-RPC 2.0 server (`contextdb mcp serve`, protocol version `2025-03-26`) so coding agents and AI assistants can store, recall, stage on branches, query virtual views, inspect resources, and run epistemic review prompts over `stdio` or Streamable HTTP.

## Exposed Tools

| Tool | Purpose |
|:-----|:--------|
| `remember` | Write a claim with `source_id`, `confidence`, `labels`, `dedup`, and optional `valid_from` |
| `recall` | Hybrid retrieval with `max_tokens` context packing and `include_sources` / `exclude_sources` |
| `recall_view` | Weighted cross-namespace virtual view retrieval with per-layer priority weights and `max_tokens` |
| `contradictions` | Structured belief diff listing conflicting claims and evidence chains |
| `retract` | Non-destructive cascade retraction across `derived_from` dependents |
| `explain_rank` | Score component delta and graph evidence comparison between two claims |
| `feedback` | Record `validate`, `refute`, `useful`, or `stale` feedback updating source credibility |
| `branch_write` | Stage a speculative claim on an isolated multi-agent memory branch |
| `branch_diff` | Inspect staged branch claims, base conflicts, interference guards, and endorsements |
| `branch_endorse` | Record a deduplicated peer agent endorsement on a staged branch |
| `branch_promote` | Promote staged branch claims into base once quorum and conflict gates pass |

## Resources and Prompts (`2025-03-26`)

- **Resource templates (`resources/templates/list` and `resources/read`):**
  - `contextdb://{namespace}/beliefs`: active beliefs and confidence scores in a namespace
  - `contextdb://{namespace}/conflicts`: structured contradiction clusters and credibility gaps
  - `contextdb://{namespace}/review-queue`: pending review tasks, source trust anomalies, and blocked branch promotions
- **Prompts (`prompts/list` and `prompts/get`):**
  - `contradiction_triage` (`namespace`): guided workflow to read `contextdb://{namespace}/conflicts`, call `explain_rank`, and recommend `validate`, `refute`, or `retract` actions
  - `pre_deploy_belief_check` (`namespace`, `topic`): pre-rollout operational verification combining `recall` and `contextdb://{namespace}/review-queue`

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
