"""contextdb Python client wrapping the REST API."""

from __future__ import annotations

from collections.abc import Callable
from typing import Any
from urllib.parse import quote

import httpx


class _BearerTokenAuth(httpx.Auth):
    def __init__(self, token: str = "", token_provider: Callable[[], str] | None = None) -> None:
        self._token = token
        self._provider = token_provider

    def auth_flow(self, request: httpx.Request):
        tok = self._provider() if self._provider is not None else self._token
        if tok:
            request.headers["Authorization"] = f"Bearer {tok}"
        yield request

from contextdb.types import (
    AcquisitionConnector,
    BudgetedRetrieveResult,
    FeedbackResult,
    IngestResult,
    Result,
    ScoreBreakdown,
    ScoreParams,
    WriteResult,
)


def _score_params_payload(score_params: ScoreParams | dict[str, Any]) -> dict[str, Any]:
    if isinstance(score_params, dict):
        return score_params
    return {
        "similarity_weight": score_params.similarity_weight,
        "confidence_weight": score_params.confidence_weight,
        "recency_weight": score_params.recency_weight,
        "utility_weight": score_params.utility_weight,
        "decay_alpha": score_params.decay_alpha,
    }


def _parse_result(r: dict[str, Any]) -> Result:
    bd = r.get("score_breakdown") or {}
    return Result(
        id=r.get("id", ""),
        namespace=r.get("namespace", ""),
        labels=r.get("labels") or [],
        properties=r.get("properties") or {},
        score=r.get("score", 0.0),
        similarity_score=r.get("similarity_score", 0.0),
        confidence_score=r.get("confidence_score", 0.0),
        recency_score=r.get("recency_score", 0.0),
        utility_score=r.get("utility_score", 0.0),
        score_breakdown=ScoreBreakdown(
            similarity=bd.get("similarity", 0.0),
            confidence=bd.get("confidence", 0.0),
            recency=bd.get("recency", 0.0),
            utility=bd.get("utility", 0.0),
        ),
        retrieval_source=r.get("retrieval_source", ""),
    )


def _parse_feedback(data: dict[str, Any]) -> FeedbackResult:
    return FeedbackResult(
        node_id=data.get("node_id", ""),
        action=data.get("action", ""),
        confidence=data.get("confidence", 0.0),
        utility=data.get("utility", 0.0),
        source_id=data.get("source_id", ""),
        source_credibility=data.get("source_credibility", 0.0),
        reason=data.get("reason", ""),
    )


class ContextDB:
    """Top-level client for a contextdb server."""

    def __init__(
        self,
        base_url: str,
        *,
        timeout: float = 30.0,
        token: str = "",
        token_provider: Callable[[], str] | None = None,
        transport: httpx.BaseTransport | None = None,
    ) -> None:
        self._base_url = base_url.rstrip("/")
        auth = _BearerTokenAuth(token=token, token_provider=token_provider) if (token or token_provider) else None
        self._client = httpx.Client(base_url=self._base_url, timeout=timeout, auth=auth, transport=transport)

    def namespace(self, name: str, mode: str = "general") -> Namespace:
        """Return a namespace handle."""
        return Namespace(self._client, name, mode)

    def ping(self) -> dict[str, Any]:
        """Health check."""
        resp = self._client.get("/v1/ping")
        resp.raise_for_status()
        return resp.json()

    def stats(self) -> dict[str, Any]:
        """Get server stats."""
        resp = self._client.get("/v1/stats")
        resp.raise_for_status()
        return resp.json()

    def version(self) -> dict[str, Any]:
        """Get server version, features, and schema migration metadata."""
        resp = self._client.get("/v1/version")
        resp.raise_for_status()
        return resp.json()

    def backends(self) -> dict[str, Any]:
        """Get configured storage backend details."""
        resp = self._client.get("/v1/backends")
        resp.raise_for_status()
        return resp.json()

    def create_api_key(
        self,
        *,
        tenant: str,
        name: str = "",
        permissions: list[str] | None = None,
        ttl_seconds: int = 0,
        expires_at: str | None = None,
    ) -> dict[str, Any]:
        """Create a dynamic API key for a tenant."""
        body: dict[str, Any] = {"tenant": tenant}
        if name:
            body["name"] = name
        if permissions:
            body["permissions"] = permissions
        if ttl_seconds > 0:
            body["ttl_seconds"] = ttl_seconds
        if expires_at:
            body["expires_at"] = expires_at
        resp = self._client.post("/v1/admin/keys", json=body)
        resp.raise_for_status()
        return resp.json()

    def list_api_keys(self) -> list[dict[str, Any]]:
        """List redacted API keys visible to the authenticated tenant."""
        resp = self._client.get("/v1/admin/keys")
        resp.raise_for_status()
        return resp.json().get("keys", [])

    def revoke_api_key(self, key_id: str) -> dict[str, Any]:
        """Revoke an API key by ID."""
        resp = self._client.post(f"/v1/admin/keys/{quote(key_id, safe='')}/revoke")
        resp.raise_for_status()
        return resp.json()

    def gdpr_public_keys(self) -> dict[str, Any]:
        """Fetch Ed25519 JWKS public keys for verifying GDPR erasure certificates."""
        resp = self._client.get("/v1/gdpr/public-keys")
        resp.raise_for_status()
        return resp.json()

    def verify_gdpr_certificate(self, certificate: dict[str, Any]) -> dict[str, Any]:
        """Verify a signed GDPR erasure certificate (returns payload on 200 or 409)."""
        resp = self._client.post("/v1/gdpr/certificates/verify", json=certificate)
        if resp.status_code not in (200, 409):
            resp.raise_for_status()
        return resp.json()

    def rotate_kms_dek(self, *, tenant: str = "", namespaces: list[str] | None = None) -> dict[str, Any]:
        """Trigger online KMS DEK rotation for a tenant."""
        body: dict[str, Any] = {}
        if tenant:
            body["tenant"] = tenant
        if namespaces:
            body["namespaces"] = namespaces
        resp = self._client.post("/v1/admin/kms/rotate", json=body)
        resp.raise_for_status()
        return resp.json()

    def retrieve_view(
        self,
        layers: list[dict[str, Any]],
        *,
        text: str = "",
        vector: list[float] | None = None,
        top_k: int = 10,
        labels: list[str] | None = None,
        max_tokens: int | None = None,
    ) -> dict[str, Any]:
        """Query a cross-namespace virtual read view with per-layer priority weights."""
        body: dict[str, Any] = {"layers": layers, "top_k": top_k}
        if text:
            body["text"] = text
        if vector is not None:
            body["vector"] = vector
        if labels:
            body["labels"] = labels
        if max_tokens is not None and max_tokens > 0:
            body["max_tokens"] = max_tokens
        resp = self._client.post("/v1/views/retrieve", json=body)
        resp.raise_for_status()
        return resp.json()

    def close(self) -> None:
        """Close the HTTP client."""
        self._client.close()

    def __enter__(self) -> ContextDB:
        return self

    def __exit__(self, *args: Any) -> None:
        self.close()


class Namespace:
    """A namespace-scoped handle for reads and writes."""

    def __init__(self, client: httpx.Client, name: str, mode: str) -> None:
        self._client = client
        self._name = name
        self._mode = mode

    def _ns_url(self, suffix: str) -> str:
        return f"/v1/namespaces/{quote(self._name, safe='')}{suffix}"

    def retract_source_assertion(
        self, node_id: str, source_id: str, reason: str = "", effective_at: str | None = None
    ) -> None:
        """Retract one source's support while preserving independent assertions."""
        body: dict[str, Any] = {"source_id": source_id, "reason": reason}
        if effective_at is not None:
            body["effective_at"] = effective_at
        resp = self._client.post(self._ns_url(f"/nodes/{quote(node_id, safe='')}/retract-source"), json=body)
        resp.raise_for_status()

    def write(
        self,
        content: str = "",
        source_id: str = "",
        labels: list[str] | None = None,
        properties: dict[str, str] | None = None,
        vector: list[float] | None = None,
        model_id: str = "",
        confidence: float = 0.0,
        valid_from: str | None = None,
        mem_type: str = "",
        dedup: bool = False,
        skip_dedup: bool = False,
        provenance: dict[str, Any] | None = None,
    ) -> WriteResult:
        """Write a node to this namespace."""
        body: dict[str, Any] = {
            "mode": self._mode,
            "content": content,
            "source_id": source_id,
        }
        if labels:
            body["labels"] = labels
        if properties:
            body["properties"] = properties
        if vector is not None:
            body["vector"] = vector
        if model_id:
            body["model_id"] = model_id
        if confidence > 0:
            body["confidence"] = confidence
        if valid_from:
            body["valid_from"] = valid_from
        if mem_type:
            body["mem_type"] = mem_type
        if dedup:
            body["dedup"] = True
        if skip_dedup:
            body["skip_dedup"] = True
        if provenance:
            body["provenance"] = provenance

        resp = self._client.post(self._ns_url("/write"), json=body)
        resp.raise_for_status()
        data = resp.json()
        return WriteResult(
            node_id=data.get("node_id", ""),
            admitted=data.get("admitted", False),
            reason=data.get("reason", ""),
            conflict_ids=data.get("conflict_ids") or [],
        )

    def get_node(self, node_id: str) -> dict[str, Any]:
        """Fetch one node by ID."""
        resp = self._client.get(self._ns_url(f"/nodes/{quote(node_id, safe='')}"))
        resp.raise_for_status()
        return resp.json()

    def _build_retrieve_body(
        self,
        *,
        vector: list[float] | None = None,
        vectors: list[list[float]] | None = None,
        text: str = "",
        seed_ids: list[str] | None = None,
        top_k: int = 10,
        candidate_k: int | None = None,
        rerank_k: int | None = None,
        labels: list[str] | None = None,
        score_params: ScoreParams | dict[str, Any] | None = None,
        as_of: str | None = None,
        valid_at: str | None = None,
        known_at: str | None = None,
        include_source_ids: list[str] | None = None,
        exclude_source_ids: list[str] | None = None,
        max_tokens: int | None = None,
    ) -> dict[str, Any]:
        body: dict[str, Any] = {"top_k": top_k}
        if candidate_k is not None:
            body["candidate_k"] = candidate_k
        if rerank_k is not None:
            body["rerank_k"] = rerank_k
        if vector is not None:
            body["vector"] = vector
        if vectors is not None:
            body["vectors"] = vectors
        if text:
            body["text"] = text
        if seed_ids:
            body["seed_ids"] = seed_ids
        if labels:
            body["labels"] = labels
        if as_of:
            body["as_of"] = as_of
        if valid_at:
            body["valid_at"] = valid_at
        if known_at:
            body["known_at"] = known_at
        if include_source_ids:
            body["include_source_ids"] = include_source_ids
        if exclude_source_ids:
            body["exclude_source_ids"] = exclude_source_ids
        if max_tokens is not None and max_tokens > 0:
            body["max_tokens"] = max_tokens
        if score_params:
            body["score_params"] = _score_params_payload(score_params)
        return body

    def retrieve(
        self,
        vector: list[float] | None = None,
        vectors: list[list[float]] | None = None,
        text: str = "",
        seed_ids: list[str] | None = None,
        top_k: int = 10,
        candidate_k: int | None = None,
        rerank_k: int | None = None,
        labels: list[str] | None = None,
        score_params: ScoreParams | dict[str, Any] | None = None,
        as_of: str | None = None,
        valid_at: str | None = None,
        known_at: str | None = None,
        include_source_ids: list[str] | None = None,
        exclude_source_ids: list[str] | None = None,
        max_tokens: int | None = None,
    ) -> list[Result]:
        """Retrieve nodes from this namespace."""
        body = self._build_retrieve_body(
            vector=vector,
            vectors=vectors,
            text=text,
            seed_ids=seed_ids,
            top_k=top_k,
            candidate_k=candidate_k,
            rerank_k=rerank_k,
            labels=labels,
            score_params=score_params,
            as_of=as_of,
            valid_at=valid_at,
            known_at=known_at,
            include_source_ids=include_source_ids,
            exclude_source_ids=exclude_source_ids,
            max_tokens=max_tokens,
        )
        resp = self._client.post(self._ns_url("/retrieve"), json=body)
        resp.raise_for_status()
        data = resp.json()
        return [_parse_result(r) for r in data.get("results", [])]

    def retrieve_budgeted(
        self,
        *,
        max_tokens: int,
        vector: list[float] | None = None,
        vectors: list[list[float]] | None = None,
        text: str = "",
        seed_ids: list[str] | None = None,
        top_k: int = 10,
        candidate_k: int | None = None,
        rerank_k: int | None = None,
        labels: list[str] | None = None,
        score_params: ScoreParams | dict[str, Any] | None = None,
        as_of: str | None = None,
        valid_at: str | None = None,
        known_at: str | None = None,
        include_source_ids: list[str] | None = None,
        exclude_source_ids: list[str] | None = None,
    ) -> BudgetedRetrieveResult:
        """Retrieve nodes packed into a token budget with envelope metadata."""
        body = self._build_retrieve_body(
            vector=vector,
            vectors=vectors,
            text=text,
            seed_ids=seed_ids,
            top_k=top_k,
            candidate_k=candidate_k,
            rerank_k=rerank_k,
            labels=labels,
            score_params=score_params,
            as_of=as_of,
            valid_at=valid_at,
            known_at=known_at,
            include_source_ids=include_source_ids,
            exclude_source_ids=exclude_source_ids,
            max_tokens=max_tokens,
        )
        resp = self._client.post(self._ns_url("/retrieve"), json=body)
        resp.raise_for_status()
        data = resp.json()
        return BudgetedRetrieveResult(
            results=[_parse_result(r) for r in data.get("results", [])],
            token_budget=data.get("token_budget", max_tokens),
            tokens_used=data.get("tokens_used", 0),
            counting_method=data.get("counting_method", ""),
            omitted_count=data.get("omitted_count", 0),
            truncated=bool(data.get("truncated", False)),
        )

    def query_dsl(self, query: str, vector: list[float] | None = None) -> dict[str, Any]:
        """Execute a Pipe or CQL query string."""
        body: dict[str, Any] = {"mode": self._mode, "query": query}
        if vector is not None:
            body["vector"] = vector
        resp = self._client.post(self._ns_url("/query"), json=body)
        resp.raise_for_status()
        return resp.json()

    def explain(self, node_id: str) -> dict[str, Any]:
        """Return a narrative explanation for a node."""
        resp = self._client.get(self._ns_url(f"/nodes/{quote(node_id, safe='')}/narrative"))
        resp.raise_for_status()
        return resp.json()

    def explain_rank(
        self,
        node_id: str,
        other_node_id: str,
        *,
        text: str = "",
        vector: list[float] | None = None,
        as_of: str | None = None,
        max_depth: int = 0,
        score_params: ScoreParams | dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        """Compare ranking factors between two nodes."""
        body: dict[str, Any] = {
            "mode": self._mode,
            "node_id": node_id,
            "other_node_id": other_node_id,
        }
        if text:
            body["text"] = text
        if vector is not None:
            body["vector"] = vector
        if as_of:
            body["as_of"] = as_of
        if max_depth:
            body["max_depth"] = max_depth
        if score_params:
            body["score_params"] = _score_params_payload(score_params)
        resp = self._client.post(self._ns_url("/rank/explain"), json=body)
        resp.raise_for_status()
        return resp.json()

    def validate_claim(self, node_id: str) -> FeedbackResult:
        """Validate a claim, increasing confidence and source credibility."""
        resp = self._client.post(
            self._ns_url(f"/nodes/{quote(node_id, safe='')}/validate"), json={"mode": self._mode}
        )
        resp.raise_for_status()
        return _parse_feedback(resp.json())

    def refute_claim(self, node_id: str, reason: str = "") -> FeedbackResult:
        """Refute a claim with a reason."""
        resp = self._client.post(
            self._ns_url(f"/nodes/{quote(node_id, safe='')}/refute"),
            json={"mode": self._mode, "reason": reason},
        )
        resp.raise_for_status()
        return _parse_feedback(resp.json())

    def mark_useful(self, node_id: str, quality: int = 4) -> FeedbackResult:
        """Mark a node as useful (SM-2 quality 1-5)."""
        resp = self._client.post(
            self._ns_url(f"/nodes/{quote(node_id, safe='')}/useful"),
            json={"mode": self._mode, "quality": quality},
        )
        resp.raise_for_status()
        return _parse_feedback(resp.json())

    def mark_stale(self, node_id: str, reason: str = "") -> FeedbackResult:
        """Mark a node as stale."""
        resp = self._client.post(
            self._ns_url(f"/nodes/{quote(node_id, safe='')}/stale"),
            json={"mode": self._mode, "reason": reason},
        )
        resp.raise_for_status()
        return _parse_feedback(resp.json())

    def feedback_events(self, after: str = "") -> list[dict[str, Any]]:
        """Return durable feedback events."""
        params = {"after": after} if after else None
        resp = self._client.get(self._ns_url("/feedback/events"), params=params)
        resp.raise_for_status()
        return resp.json().get("events", [])

    def source_trust_timeline(self, source_id: str, after: str = "") -> list[dict[str, Any]]:
        """Return source credibility timeline points."""
        params = {"after": after} if after else None
        resp = self._client.get(self._ns_url(f"/sources/{quote(source_id, safe='')}/trust"), params=params)
        resp.raise_for_status()
        return resp.json().get("points", [])

    def knowledge_gaps(self, *, top_k: int = 0, min_gap_size: float = 0.0, max_gaps: int = 0) -> dict[str, Any]:
        """Detect sparse knowledge gaps in this namespace."""
        body: dict[str, Any] = {"mode": self._mode}
        if top_k:
            body["top_k"] = top_k
        if min_gap_size:
            body["min_gap_size"] = min_gap_size
        if max_gaps:
            body["max_gaps"] = max_gaps
        resp = self._client.post(self._ns_url("/gaps"), json=body)
        resp.raise_for_status()
        return resp.json()

    def acquisition_plan(
        self, *, top_k: int = 0, min_gap_size: float = 0.0, max_gaps: int = 0, budget: int = 0
    ) -> dict[str, Any]:
        """Build a prioritized knowledge acquisition plan."""
        body: dict[str, Any] = {"mode": self._mode}
        if top_k:
            body["top_k"] = top_k
        if min_gap_size:
            body["min_gap_size"] = min_gap_size
        if max_gaps:
            body["max_gaps"] = max_gaps
        if budget:
            body["budget"] = budget
        resp = self._client.post(self._ns_url("/acquisition/plan"), json=body)
        resp.raise_for_status()
        return resp.json()

    def review_queue(
        self, *, status: str = "", owner: str = "", source_id: str = "", limit: int = 0
    ) -> list[dict[str, Any]]:
        """Fetch review queue items."""
        params: dict[str, Any] = {}
        if status:
            params["status"] = status
        if owner:
            params["owner"] = owner
        if source_id:
            params["source_id"] = source_id
        if limit:
            params["limit"] = str(limit)
        resp = self._client.get(self._ns_url("/review/queue"), params=params or None)
        resp.raise_for_status()
        return resp.json().get("items", [])

    def record_review_decision(
        self,
        review_id: str,
        status: str,
        *,
        owner: str = "",
        decision: str = "",
        note: str = "",
        recheck_at: str | None = None,
    ) -> dict[str, Any]:
        """Record a review workflow decision."""
        body: dict[str, Any] = {"mode": self._mode, "review_id": review_id, "status": status}
        if owner:
            body["owner"] = owner
        if decision:
            body["decision"] = decision
        if note:
            body["note"] = note
        if recheck_at:
            body["recheck_at"] = recheck_at
        resp = self._client.post(self._ns_url("/review/decisions"), json=body)
        resp.raise_for_status()
        return resp.json()

    def pending_writes(self) -> list[dict[str, Any]]:
        """List pending recovery write intents."""
        resp = self._client.get(self._ns_url("/recovery/pending"))
        resp.raise_for_status()
        return resp.json().get("pending", [])

    def reconcile_recovery(self) -> dict[str, Any]:
        """Reconcile pending recovery write intents."""
        resp = self._client.post(self._ns_url("/recovery/reconcile"), json={})
        resp.raise_for_status()
        return resp.json()

    def belief_diff(self, node_ids: list[str] | None = None) -> dict[str, Any]:
        """Compute belief diff across active claims in this namespace."""
        params = {"node_ids": ",".join(node_ids)} if node_ids else None
        resp = self._client.get(self._ns_url("/belief-diff"), params=params)
        resp.raise_for_status()
        return resp.json()

    def gdpr_erase(
        self,
        *,
        source_id: str = "",
        entity_name: str = "",
        node_ids: list[str] | None = None,
        reason: str = "",
    ) -> dict[str, Any]:
        """Execute GDPR erasure for a source, entity, or node list."""
        body: dict[str, Any] = {}
        if source_id:
            body["source_id"] = source_id
        if entity_name:
            body["entity_name"] = entity_name
        if node_ids:
            body["node_ids"] = node_ids
        if reason:
            body["reason"] = reason
        resp = self._client.post(self._ns_url("/gdpr/erase"), json=body)
        resp.raise_for_status()
        return resp.json()

    def ingest_text(self, text: str, source_id: str = "") -> IngestResult:
        """Ingest raw text through the extraction pipeline."""
        body = {
            "mode": self._mode,
            "text": text,
            "source_id": source_id,
        }
        resp = self._client.post(self._ns_url("/ingest"), json=body)
        resp.raise_for_status()
        data = resp.json()
        return IngestResult(
            nodes_written=data.get("nodes_written", 0),
            edges_written=data.get("edges_written", 0),
            rejected=data.get("rejected", 0),
        )

    def label_source(self, external_id: str, labels: list[str]) -> None:
        """Set labels on a source."""
        body = {
            "mode": self._mode,
            "external_id": external_id,
            "labels": labels,
        }
        resp = self._client.post(self._ns_url("/sources/label"), json=body)
        resp.raise_for_status()

    def acquisition_execution(
        self,
        connectors: list[AcquisitionConnector],
        *,
        top_k: int = 0,
        min_gap_size: float = 0.0,
        max_gaps: int = 0,
        budget: int = 0,
        task_ids: list[str] | None = None,
        allowed_source_ids: list[str] | None = None,
        max_results: int = 0,
        max_attempts: int = 0,
        execute: bool = False,
        review_before_admission: bool = False,
    ) -> dict[str, Any]:
        """Preview or execute connector-specific acquisition workflows."""
        body: dict[str, Any] = {
            "mode": self._mode,
            "connectors": [
                {
                    "id": c.id,
                    "type": c.type,
                    "endpoint": c.endpoint,
                    "allowed_source_ids": c.allowed_source_ids,
                    "default_labels": c.default_labels,
                    "headers": c.headers,
                }
                for c in connectors
            ],
            "execute": execute,
            "review_before_admission": review_before_admission,
        }
        if top_k:
            body["top_k"] = top_k
        if min_gap_size:
            body["min_gap_size"] = min_gap_size
        if max_gaps:
            body["max_gaps"] = max_gaps
        if budget:
            body["budget"] = budget
        if task_ids:
            body["task_ids"] = task_ids
        if allowed_source_ids:
            body["allowed_source_ids"] = allowed_source_ids
        if max_results:
            body["max_results"] = max_results
        if max_attempts:
            body["max_attempts"] = max_attempts

        resp = self._client.post(self._ns_url("/acquisition/execute"), json=body)
        resp.raise_for_status()
        return resp.json()

    def acquisition_review_candidates(self) -> list[dict[str, Any]]:
        resp = self._client.get(self._ns_url("/acquisition/review/candidates"), params={"mode": self._mode})
        resp.raise_for_status()
        return resp.json()["candidates"]

    def decide_acquisition_candidate(
        self, candidate_id: str, action: str, *, actor: str = "", note: str = ""
    ) -> dict[str, Any]:
        if action not in ("approve", "reject"):
            raise ValueError("action must be approve or reject")
        resp = self._client.post(
            self._ns_url(f"/acquisition/review/candidates/{quote(candidate_id, safe='')}/{action}"),
            json={"mode": self._mode, "actor": actor, "note": note},
        )
        resp.raise_for_status()
        return resp.json()

    def run_review_worker(
        self,
        *,
        execute: bool = False,
        limit: int = 25,
        allowed_actions: list[str] | None = None,
        evaluator: str = "rules",
    ) -> dict[str, Any]:
        resp = self._client.post(
            self._ns_url("/review/worker/cycle"),
            json={"execute": execute, "limit": limit, "allowed_actions": allowed_actions or [], "evaluator": evaluator},
        )
        resp.raise_for_status()
        return resp.json()

    def review_worker_runs(self) -> list[dict[str, Any]]:
        resp = self._client.get(self._ns_url("/review/worker/runs"))
        resp.raise_for_status()
        return resp.json()["runs"]

    def acquisition_execution_receipts(self, after: str = "") -> list[dict[str, Any]]:
        """Return append-only acquisition connector execution receipts."""
        params = {"mode": self._mode}
        if after:
            params["after"] = after
        resp = self._client.get(self._ns_url("/acquisition/receipts"), params=params)
        resp.raise_for_status()
        return resp.json().get("receipts", [])

    def acquisition_retry_candidates(self, after: str = "") -> list[dict[str, Any]]:
        """Return unresolved failed acquisition connector attempts."""
        params = {"mode": self._mode}
        if after:
            params["after"] = after
        resp = self._client.get(self._ns_url("/acquisition/retry-candidates"), params=params)
        resp.raise_for_status()
        return resp.json().get("candidates", [])

    def acquisition_retry_recommendations(self, after: str = "") -> list[dict[str, Any]]:
        """Return read-only acquisition retry backoff guidance."""
        params = {"mode": self._mode}
        if after:
            params["after"] = after
        resp = self._client.get(self._ns_url("/acquisition/retry-recommendations"), params=params)
        resp.raise_for_status()
        return resp.json().get("recommendations", [])

    def branch_write(
        self,
        branch_id: str,
        content: str = "",
        source_id: str = "",
        labels: list[str] | None = None,
        properties: dict[str, str] | None = None,
        vector: list[float] | None = None,
        model_id: str = "",
        confidence: float = 0.0,
        valid_from: str | None = None,
        dedup: bool = False,
        skip_dedup: bool = False,
        provenance: dict[str, Any] | None = None,
    ) -> WriteResult:
        """Stage a claim inside an isolated agent memory branch."""
        body: dict[str, Any] = {
            "mode": self._mode,
            "content": content,
            "source_id": source_id,
        }
        if labels:
            body["labels"] = labels
        if properties:
            body["properties"] = properties
        if vector is not None:
            body["vector"] = vector
        if model_id:
            body["model_id"] = model_id
        if confidence > 0:
            body["confidence"] = confidence
        if valid_from:
            body["valid_from"] = valid_from
        if dedup:
            body["dedup"] = True
        if skip_dedup:
            body["skip_dedup"] = True
        if provenance:
            body["provenance"] = provenance
        resp = self._client.post(self._ns_url(f"/branches/{quote(branch_id, safe='')}/write"), json=body)
        resp.raise_for_status()
        data = resp.json()
        return WriteResult(
            node_id=data.get("node_id", ""),
            admitted=data.get("admitted", False),
            reason=data.get("reason", ""),
            conflict_ids=data.get("conflict_ids") or [],
        )

    def branch_retrieve(
        self,
        branch_id: str,
        *,
        vector: list[float] | None = None,
        text: str = "",
        top_k: int = 10,
        labels: list[str] | None = None,
        as_of: str | None = None,
        include_source_ids: list[str] | None = None,
        exclude_source_ids: list[str] | None = None,
        max_tokens: int | None = None,
    ) -> list[Result]:
        """Retrieve merged base and staged branch claims."""
        body = self._build_retrieve_body(
            vector=vector,
            text=text,
            top_k=top_k,
            labels=labels,
            as_of=as_of,
            include_source_ids=include_source_ids,
            exclude_source_ids=exclude_source_ids,
            max_tokens=max_tokens,
        )
        body["mode"] = self._mode
        resp = self._client.post(self._ns_url(f"/branches/{quote(branch_id, safe='')}/retrieve"), json=body)
        resp.raise_for_status()
        return [_parse_result(r) for r in resp.json().get("results", [])]

    def branch_diff(self, branch_id: str) -> dict[str, Any]:
        """Inspect staged branch nodes, conflicts, and interference blocks."""
        resp = self._client.get(
            self._ns_url(f"/branches/{quote(branch_id, safe='')}/diff"),
            params={"mode": self._mode},
        )
        resp.raise_for_status()
        return resp.json()

    def branch_endorse(self, branch_id: str, agent_id: str, note: str = "") -> dict[str, Any]:
        """Record an agent endorsement for a staged branch."""
        body: dict[str, Any] = {"agent_id": agent_id, "mode": self._mode}
        if note:
            body["note"] = note
        resp = self._client.post(self._ns_url(f"/branches/{quote(branch_id, safe='')}/endorse"), json=body)
        resp.raise_for_status()
        return resp.json()

    def branch_endorsements(self, branch_id: str) -> list[dict[str, Any]]:
        """List distinct agent endorsements recorded for a staged branch."""
        resp = self._client.get(
            self._ns_url(f"/branches/{quote(branch_id, safe='')}/endorsements"),
            params={"mode": self._mode},
        )
        resp.raise_for_status()
        return resp.json().get("endorsements", [])

    def branch_promote(
        self,
        branch_id: str,
        *,
        allow_conflicts: bool = False,
        allow_interference: bool = False,
        required_quorum: int = 0,
        queue_blocked_for_review: bool = False,
        actor: str = "",
        reason: str = "",
    ) -> dict[str, Any]:
        """Promote staged branch claims into the base namespace (returns body on 200 or 409)."""
        body: dict[str, Any] = {}
        if allow_conflicts:
            body["allow_conflicts"] = True
        if allow_interference:
            body["allow_interference"] = True
        if required_quorum > 0:
            body["required_quorum"] = required_quorum
        if queue_blocked_for_review:
            body["queue_blocked_for_review"] = True
        if actor:
            body["actor"] = actor
        if reason:
            body["reason"] = reason
        resp = self._client.post(
            self._ns_url(f"/branches/{quote(branch_id, safe='')}/promote"),
            params={"mode": self._mode},
            json=body,
        )
        if resp.status_code not in (200, 409):
            resp.raise_for_status()
        return resp.json()

    def branch_discard(self, branch_id: str, reason: str = "") -> dict[str, Any]:
        """Discard all staged claims in a branch."""
        params = {"mode": self._mode}
        if reason:
            params["reason"] = reason
        resp = self._client.delete(self._ns_url(f"/branches/{quote(branch_id, safe='')}"), params=params)
        resp.raise_for_status()
        return resp.json()

    def verify_audit_chain(self) -> dict[str, Any]:
        """Verify the hash-chained tamper-evident audit log (returns report on 200 or 409)."""
        resp = self._client.get(self._ns_url("/audit/verify"))
        if resp.status_code not in (200, 409):
            resp.raise_for_status()
        return resp.json()

    def calibration(self) -> dict[str, Any]:
        """Fetch the latest persisted confidence calibration snapshot."""
        resp = self._client.get(self._ns_url("/calibration"))
        resp.raise_for_status()
        return resp.json()

    def fit_calibration(self) -> dict[str, Any]:
        """Trigger an on-demand Platt calibration fit for this namespace."""
        resp = self._client.post(self._ns_url("/calibration/fit"), json={})
        resp.raise_for_status()
        return resp.json()

    def governance_policy(self) -> dict[str, Any]:
        """Fetch the declarative governance policy for this namespace."""
        resp = self._client.get(self._ns_url("/policy"))
        resp.raise_for_status()
        return resp.json()

    def set_governance_policy(self, policy: dict[str, Any]) -> dict[str, Any]:
        """Set or update the declarative governance policy for this namespace."""
        resp = self._client.put(self._ns_url("/policy"), json=policy)
        resp.raise_for_status()
        return resp.json()
