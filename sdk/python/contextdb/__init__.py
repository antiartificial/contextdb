"""contextdb Python SDK — connect to a contextdb server via REST."""

from contextdb.async_client import AsyncContextDB, AsyncNamespace
from contextdb.client import ContextDB, Namespace
from contextdb.types import (
    AcquisitionConnector,
    BudgetedRetrieveResult,
    FeedbackResult,
    IngestResult,
    Result,
    RetrieveRequest,
    ScoreBreakdown,
    ScoreParams,
    WriteRequest,
    WriteResult,
)

__all__ = [
    "ContextDB",
    "Namespace",
    "AsyncContextDB",
    "AsyncNamespace",
    "AcquisitionConnector",
    "BudgetedRetrieveResult",
    "FeedbackResult",
    "IngestResult",
    "Result",
    "RetrieveRequest",
    "ScoreBreakdown",
    "ScoreParams",
    "WriteRequest",
    "WriteResult",
]
__version__ = "0.123.0"
