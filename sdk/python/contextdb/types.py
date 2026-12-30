"""Type definitions for the contextdb Python SDK."""

from __future__ import annotations

from dataclasses import dataclass, field
from typing import Any


@dataclass
class WriteRequest:
    """Request to write a node."""

    content: str = ""
    source_id: str = ""
    labels: list[str] = field(default_factory=list)
    properties: dict[str, str] = field(default_factory=dict)
    vector: list[float] | None = None
    model_id: str = ""
    confidence: float = 0.0
    valid_from: str | None = None
    mem_type: str = ""
    dedup: bool = False
    skip_dedup: bool = False
    provenance: dict[str, Any] | None = None


@dataclass
class WriteResult:
    """Result of a write operation."""

    node_id: str = ""
    admitted: bool = False
    reason: str = ""
    conflict_ids: list[str] = field(default_factory=list)


@dataclass
class RetrieveRequest:
    """Request to retrieve nodes."""

    vector: list[float] | None = None
    vectors: list[list[float]] | None = None
    text: str = ""
    seed_ids: list[str] = field(default_factory=list)
    top_k: int = 10
    candidate_k: int | None = None
    rerank_k: int | None = None
    labels: list[str] = field(default_factory=list)
    score_params: ScoreParams | None = None
    as_of: str | None = None
    valid_at: str | None = None
    known_at: str | None = None
    include_source_ids: list[str] = field(default_factory=list)
    exclude_source_ids: list[str] = field(default_factory=list)
    max_tokens: int | None = None


@dataclass
class ScoreParams:
    """Scoring parameter overrides."""

    similarity_weight: float = 0.0
    confidence_weight: float = 0.0
    recency_weight: float = 0.0
    utility_weight: float = 0.0
    decay_alpha: float = 0.0


@dataclass
class ScoreBreakdown:
    """Weighted score component contributions."""

    similarity: float = 0.0
    confidence: float = 0.0
    recency: float = 0.0
    utility: float = 0.0


@dataclass
class Result:
    """A single retrieval result."""

    id: str = ""
    namespace: str = ""
    labels: list[str] = field(default_factory=list)
    properties: dict[str, Any] = field(default_factory=dict)
    score: float = 0.0
    similarity_score: float = 0.0
    confidence_score: float = 0.0
    recency_score: float = 0.0
    utility_score: float = 0.0
    score_breakdown: ScoreBreakdown = field(default_factory=ScoreBreakdown)
    retrieval_source: str = ""


@dataclass
class BudgetedRetrieveResult:
    """Token-budgeted retrieval envelope."""

    results: list[Result] = field(default_factory=list)
    token_budget: int = 0
    tokens_used: int = 0
    counting_method: str = ""
    omitted_count: int = 0
    truncated: bool = False


@dataclass
class FeedbackResult:
    """Result of a feedback action (validate, refute, useful, stale)."""

    node_id: str = ""
    action: str = ""
    confidence: float = 0.0
    utility: float = 0.0
    source_id: str = ""
    source_credibility: float = 0.0
    reason: str = ""


@dataclass
class IngestResult:
    """Result of a text ingestion."""

    nodes_written: int = 0
    edges_written: int = 0
    rejected: int = 0


@dataclass
class AcquisitionConnector:
    """Connector used by acquisition execution workflows."""

    id: str
    type: str
    endpoint: str = ""
    allowed_source_ids: list[str] = field(default_factory=list)
    default_labels: list[str] = field(default_factory=list)
    headers: dict[str, str] = field(default_factory=dict)
