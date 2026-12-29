"""Thin LangGraph Store adapter backed by ContextDB."""

from __future__ import annotations

import json
from dataclasses import dataclass, field
from typing import Any

from contextdb.async_client import AsyncContextDB
from contextdb.client import ContextDB
from contextdb.types import Result


@dataclass
class LangGraphItem:
    """LangGraph-compatible memory item carrying epistemic metadata."""

    namespace: tuple[str, ...]
    key: str
    value: dict[str, Any]
    score: float = 0.0
    confidence: float = 0.0
    source_id: str = ""
    metadata: dict[str, Any] = field(default_factory=dict)


def _ns_name(namespace: tuple[str, ...] | str) -> str:
    if isinstance(namespace, str):
        return namespace
    return "/".join(part.strip("/") for part in namespace if part)


def _to_item(namespace: tuple[str, ...] | str, r: Result) -> LangGraphItem:
    ns_tuple = (namespace,) if isinstance(namespace, str) else tuple(namespace)
    props = r.properties or {}
    text = str(props.get("content") or props.get("text") or "")
    value: dict[str, Any] = {"content": text, **props}
    return LangGraphItem(
        namespace=ns_tuple,
        key=str(props.get("lg_key") or r.id),
        value=value,
        score=r.score,
        confidence=r.confidence_score,
        source_id=str(props.get("source_id") or ""),
        metadata={
            "node_id": r.id,
            "labels": r.labels,
            "retrieval_source": r.retrieval_source,
        },
    )


class ContextDBLangGraphStore:
    """Drop-in LangGraph-style store supporting sync and async ContextDB clients."""

    def __init__(
        self,
        client: ContextDB | AsyncContextDB,
        *,
        mode: str = "agent_memory",
        default_source_id: str = "langgraph",
    ) -> None:
        self._client = client
        self._mode = mode
        self._default_source_id = default_source_id

    def put(
        self,
        namespace: tuple[str, ...] | str,
        key: str,
        value: dict[str, Any],
        *,
        source_id: str | None = None,
        confidence: float = 0.8,
        labels: list[str] | None = None,
    ) -> str:
        if not isinstance(self._client, ContextDB):
            raise TypeError("put() requires a sync ContextDB client; use aput() with AsyncContextDB")
        content = str(value.get("content") or value.get("text") or json.dumps(value, sort_keys=True))
        props = {str(k): str(v) for k, v in value.items() if k not in ("content", "text")}
        props["lg_key"] = key
        ns = self._client.namespace(_ns_name(namespace), mode=self._mode)
        res = ns.write(
            content=content,
            source_id=source_id or self._default_source_id,
            confidence=confidence,
            labels=labels or ["LangGraphMemory"],
            properties=props,
        )
        return res.node_id

    async def aput(
        self,
        namespace: tuple[str, ...] | str,
        key: str,
        value: dict[str, Any],
        *,
        source_id: str | None = None,
        confidence: float = 0.8,
        labels: list[str] | None = None,
    ) -> str:
        if not isinstance(self._client, AsyncContextDB):
            raise TypeError("aput() requires an AsyncContextDB client")
        content = str(value.get("content") or value.get("text") or json.dumps(value, sort_keys=True))
        props = {str(k): str(v) for k, v in value.items() if k not in ("content", "text")}
        props["lg_key"] = key
        ns = self._client.namespace(_ns_name(namespace), mode=self._mode)
        res = await ns.write(
            content=content,
            source_id=source_id or self._default_source_id,
            confidence=confidence,
            labels=labels or ["LangGraphMemory"],
            properties=props,
        )
        return res.node_id

    def search(
        self,
        namespace: tuple[str, ...] | str,
        *,
        query: str,
        limit: int = 10,
        max_tokens: int | None = None,
    ) -> list[LangGraphItem]:
        if not isinstance(self._client, ContextDB):
            raise TypeError("search() requires a sync ContextDB client; use asearch() with AsyncContextDB")
        ns = self._client.namespace(_ns_name(namespace), mode=self._mode)
        if max_tokens is not None and max_tokens > 0:
            budgeted = ns.retrieve_budgeted(text=query, top_k=limit, max_tokens=max_tokens)
            return [_to_item(namespace, r) for r in budgeted.results]
        results = ns.retrieve(text=query, top_k=limit)
        return [_to_item(namespace, r) for r in results]

    async def asearch(
        self,
        namespace: tuple[str, ...] | str,
        *,
        query: str,
        limit: int = 10,
        max_tokens: int | None = None,
    ) -> list[LangGraphItem]:
        if not isinstance(self._client, AsyncContextDB):
            raise TypeError("asearch() requires an AsyncContextDB client")
        ns = self._client.namespace(_ns_name(namespace), mode=self._mode)
        if max_tokens is not None and max_tokens > 0:
            budgeted = await ns.retrieve_budgeted(text=query, top_k=limit, max_tokens=max_tokens)
            return [_to_item(namespace, r) for r in budgeted.results]
        results = await ns.retrieve(text=query, top_k=limit)
        return [_to_item(namespace, r) for r in results]
