"""Thin LlamaIndex retriever and chat-memory adapters backed by ContextDB."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any

from contextdb.async_client import AsyncContextDB
from contextdb.client import ContextDB
from contextdb.types import Result


@dataclass
class LlamaIndexNodeWithScore:
    """Lightweight LlamaIndex NodeWithScore-compatible wrapper."""

    node_id: str
    text: str
    score: float
    metadata: dict[str, Any] = field(default_factory=dict)

    def get_content(self) -> str:
        return self.text


def _to_node_with_score(r: Result) -> LlamaIndexNodeWithScore:
    props = r.properties or {}
    text = str(props.get("content") or props.get("text") or "")
    return LlamaIndexNodeWithScore(
        node_id=r.id,
        text=text,
        score=r.score,
        metadata={
            "namespace": r.namespace,
            "labels": r.labels,
            "confidence": r.confidence_score,
            "recency": r.recency_score,
            "utility": r.utility_score,
            "retrieval_source": r.retrieval_source,
            "source_id": props.get("source_id", ""),
        },
    )


class ContextDBLlamaIndexRetriever:
    """LlamaIndex-compatible retriever supporting token-budgeted epistemic recall."""

    def __init__(
        self,
        client: ContextDB | AsyncContextDB,
        namespace: str,
        *,
        mode: str = "general",
        top_k: int = 8,
        max_tokens: int | None = None,
    ) -> None:
        self._client = client
        self._namespace = namespace
        self._mode = mode
        self._top_k = top_k
        self._max_tokens = max_tokens

    def retrieve(self, query: str) -> list[LlamaIndexNodeWithScore]:
        if not isinstance(self._client, ContextDB):
            raise TypeError("retrieve() requires a sync ContextDB client; use aretrieve() with AsyncContextDB")
        ns = self._client.namespace(self._namespace, mode=self._mode)
        if self._max_tokens and self._max_tokens > 0:
            budgeted = ns.retrieve_budgeted(text=query, top_k=self._top_k, max_tokens=self._max_tokens)
            return [_to_node_with_score(r) for r in budgeted.results]
        return [_to_node_with_score(r) for r in ns.retrieve(text=query, top_k=self._top_k)]

    async def aretrieve(self, query: str) -> list[LlamaIndexNodeWithScore]:
        if not isinstance(self._client, AsyncContextDB):
            raise TypeError("aretrieve() requires an AsyncContextDB client")
        ns = self._client.namespace(self._namespace, mode=self._mode)
        if self._max_tokens and self._max_tokens > 0:
            budgeted = await ns.retrieve_budgeted(text=query, top_k=self._top_k, max_tokens=self._max_tokens)
            return [_to_node_with_score(r) for r in budgeted.results]
        return [_to_node_with_score(r) for r in await ns.retrieve(text=query, top_k=self._top_k)]


class ContextDBLlamaIndexMemory:
    """LlamaIndex-compatible conversational memory with feedback and token budgets."""

    def __init__(
        self,
        client: ContextDB,
        namespace: str,
        *,
        token_limit: int = 1500,
        source_id: str = "llamaindex-chat",
    ) -> None:
        self._ns = client.namespace(namespace, mode="agent_memory")
        self._token_limit = token_limit
        self._source_id = source_id

    def put(self, role: str, content: str, *, confidence: float = 0.85) -> str:
        res = self._ns.write(
            content=content,
            source_id=f"{self._source_id}:{role}",
            confidence=confidence,
            labels=["ChatMessage", role],
            properties={"role": role},
        )
        return res.node_id

    def get(self, query: str, *, top_k: int = 10) -> list[dict[str, Any]]:
        budgeted = self._ns.retrieve_budgeted(text=query, top_k=top_k, max_tokens=self._token_limit)
        return [
            {
                "node_id": r.id,
                "role": (r.properties or {}).get("role", "assistant"),
                "content": (r.properties or {}).get("content") or (r.properties or {}).get("text") or "",
                "score": r.score,
                "confidence": r.confidence_score,
            }
            for r in budgeted.results
        ]

    def mark_useful(self, node_id: str) -> None:
        self._ns.mark_useful(node_id)
