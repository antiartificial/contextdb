"""PydanticAI memory dependency & toolset adapter backed by ContextDB."""

from __future__ import annotations

from typing import Any

from contextdb.client import ContextDB


class ContextDBPydanticAIMemory:
    """Dependency object exposing remember, recall, and feedback tools for PydanticAI agents."""

    def __init__(
        self,
        client: ContextDB,
        *,
        namespace: str = "pydantic-ai",
        mode: str = "agent_memory",
        agent_id: str = "pydantic-agent",
        max_tokens: int = 1200,
    ) -> None:
        self._client = client
        self._ns = client.namespace(namespace, mode=mode)
        self._agent_id = agent_id
        self._max_tokens = max_tokens

    def remember(self, content: str, *, confidence: float = 0.85, labels: list[str] | None = None) -> dict[str, Any]:
        res = self._ns.write(
            content=content,
            source_id=self._agent_id,
            confidence=confidence,
            labels=labels or ["Claim"],
            provenance={"agent_id": self._agent_id},
        )
        return {"node_id": res.node_id, "admitted": res.admitted, "conflict_ids": res.conflict_ids}

    def recall(self, query: str, *, top_k: int = 5, max_tokens: int | None = None) -> dict[str, Any]:
        budget = max_tokens or self._max_tokens
        res = self._ns.retrieve_budgeted(text=query, top_k=top_k, max_tokens=budget)
        return {
            "tokens_used": res.tokens_used,
            "truncated": res.truncated,
            "items": [
                {"id": r.id, "text": r.properties.get("text", ""), "score": r.score, "confidence": r.confidence_score}
                for r in res.results
            ],
        }

    def recall_layers(self, layers: list[dict[str, Any]], query: str, *, top_k: int = 5) -> dict[str, Any]:
        return self._client.retrieve_view(layers, text=query, top_k=top_k, max_tokens=self._max_tokens)

    def as_tools(self) -> list[Any]:
        """Return callable tool functions ready for PydanticAI Agent(tools=...)."""
        return [self.remember, self.recall]
