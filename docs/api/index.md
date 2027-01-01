---
title: API Reference
---

# API Reference

ContextDB exposes eight interfaces for applications, AI agents, and operators:

- [**Go SDK**](go-sdk): the primary embedded and client library (`pkg/client`, `pkg/advanced`)
- [**gRPC API**](grpc): JSON-over-gRPC and `WatchEvents` streams on port `7700`
- [**REST API**](rest): HTTP/JSON `/v1` contract and SSE `/events/stream` on port `7701`
- [**MCP Server**](mcp): Model Context Protocol `2025-03-26` (Tools, Resources, Prompts) over stdio or Streamable HTTP
- [**GraphQL API**](graphql): graph-shaped search and epistemic inspection on `/graphql`
- [**Python SDK**](python-sdk): sync/async REST client plus LangGraph, LlamaIndex, CrewAI, and PydanticAI adapters
- [**TypeScript SDK**](typescript-sdk): ESM REST client plus Vercel AI SDK and OpenAI Agents adapters
- [**Query DSL**](dsl): Pipe syntax and CQL query languages (also available interactively via `contextdb shell`)

The Go SDK supports all four deployment modes (`embedded`, `standard`, `scaled`, `remote`). The Python and TypeScript SDKs connect to a running ContextDB server over REST.
