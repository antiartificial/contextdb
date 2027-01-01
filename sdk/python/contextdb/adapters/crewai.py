"""CrewAI memory storage adapter backed by ContextDB."""

from __future__ import annotations

from typing import Any

from contextdb.client import ContextDB


class ContextDBCrewAIMemory:
    """Drop-in CrewAI memory storage adapter using ContextDB epistemic namespaces."""

    def __init__(
        self,
        client: ContextDB,
        *,
        namespace: str = "crewai",
        mode: str = "agent_memory",
        source_id: str = "crewai-agent",
        max_tokens: int = 1200,
    ) -> None:
        self._ns = client.namespace(namespace, mode=mode)
        self._source_id = source_id
        self._max_tokens = max_tokens

    def save(self, value: str, metadata: dict[str, Any] | None = None, *, agent: str = "") -> str:
        """Persist a CrewAI memory entry and return its node ID."""
        props = {str(k): str(v) for k, v in (metadata or {}).items()}
        src = agent or self._source_id
        res = self._ns.write(
            content=value,
            source_id=src,
            labels=["CrewAIMemory"],
            properties=props or None,
            mem_type="episodic",
            provenance={"agent_id": src},
        )
        return res.node_id

    def search(self, query: str, *, limit: int = 5, score_threshold: float = 0.0) -> list[dict[str, Any]]:
        """Search CrewAI memories with token-budgeted ContextDB retrieval."""
        budgeted = self._ns.retrieve_budgeted(text=query, top_k=limit, max_tokens=self._max_tokens)
        out: list[dict[str, Any]] = []
        for item in budgeted.results:
            if item.score < score_threshold:
                continue
            out.append(
                {
                    "id": item.id,
                    "context": item.properties.get("text", ""),
                    "score": item.score,
                    "metadata": item.properties,
                }
            )
        return out

    def reset(self, *, reason: str = "crewai reset") -> dict[str, Any]:
        """Erase memories asserted by this adapter's source ID."""
        return self._ns.gdpr_erase(source_id=self._source_id, reason=reason)
