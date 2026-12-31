"""Tests for the contextdb Python SDK.

These tests require a running contextdb server at localhost:7701.
Start one with: make run
"""

import asyncio
import json
import os

import httpx
import pytest

from contextdb import ContextDB
from contextdb.async_client import AsyncNamespace
from contextdb.client import Namespace


SERVER_URL = os.environ.get("CONTEXTDB_URL", "http://localhost:7701")


def test_retrieve_sends_independent_candidate_and_rerank_budgets():
    requests: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        return httpx.Response(200, json={"results": []})

    with httpx.Client(base_url="https://api.example", transport=httpx.MockTransport(handler)) as http_client:
        namespace = Namespace(http_client, "ns", "general")
        assert namespace.retrieve(text="INV-8Q7A", top_k=3, candidate_k=40, rerank_k=12) == []
    body = json.loads(requests[0].content)
    assert body["top_k"] == 3
    assert body["candidate_k"] == 40
    assert body["rerank_k"] == 12


def test_source_retraction_sends_scoped_correction():
    requests: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        return httpx.Response(204)

    with httpx.Client(base_url="https://api.example", transport=httpx.MockTransport(handler)) as http_client:
        Namespace(http_client, "team/a", "general").retract_source_assertion("node-1", "ledger/a", "corrected")
    assert requests[0].url.path.endswith("/namespaces/team/a/nodes/node-1/retract-source")
    assert json.loads(requests[0].content) == {"source_id": "ledger/a", "reason": "corrected"}


@pytest.fixture
def db():
    client = ContextDB(SERVER_URL)
    yield client
    client.close()


@pytest.mark.skipif(
    os.environ.get("CONTEXTDB_INTEGRATION") != "1",
    reason="Set CONTEXTDB_INTEGRATION=1 and start server to run",
)
class TestContextDBIntegration:
    def test_ping(self, db):
        result = db.ping()
        assert result["status"] == "ok"

    def test_stats(self, db):
        result = db.stats()
        assert "Mode" in result or "mode" in result

    def test_write_and_retrieve(self, db):
        ns = db.namespace("py-test", mode="general")

        # Write
        result = ns.write(
            content="Python SDK works",
            source_id="pytest",
            labels=["Claim"],
            vector=[0.1, 0.2, 0.3, 0.4],
        )
        assert result.admitted is True
        assert result.node_id != ""

        # Retrieve
        results = ns.retrieve(
            vector=[0.1, 0.2, 0.3, 0.4],
            top_k=5,
        )
        assert len(results) > 0
        assert results[0].score > 0

    def test_retrieve_with_text(self, db):
        ns = db.namespace("py-test-text", mode="general")

        # Write with vector
        ns.write(
            content="Go is a fast language",
            source_id="test",
            labels=["Claim"],
            vector=[0.5, 0.5, 0.5, 0.5],
        )

        # Retrieve with text (requires server-side embedder)
        results = ns.retrieve(text="What is Go?", top_k=5)
        # Without embedder, this returns empty - that's OK
        assert isinstance(results, list)

    def test_label_filter(self, db):
        ns = db.namespace("py-test-filter", mode="general")

        ns.write(
            content="labeled node",
            source_id="test",
            labels=["Special"],
            vector=[0.3, 0.3, 0.3, 0.3],
        )

        results = ns.retrieve(
            vector=[0.3, 0.3, 0.3, 0.3],
            top_k=5,
            labels=["Special"],
        )
        for r in results:
            assert "Special" in r.labels


def test_acquisition_review_sync_contract_uses_escaped_paths_and_dry_run_default():
    requests: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        if request.url.path.endswith("/candidates"):
            return httpx.Response(200, json={"candidates": [{"candidate_id": "candidate/1"}]})
        if request.url.path.endswith("/approve"):
            return httpx.Response(200, json={"decision": {"status": "admitted"}})
        if request.url.path.endswith("/cycle"):
            return httpx.Response(200, json={"dry_run": True})
        if request.url.path.endswith("/runs"):
            return httpx.Response(200, json={"runs": [{"run_id": "run-1"}]})
        return httpx.Response(200, json={"summary": {"review_candidates": 1}})

    transport = httpx.MockTransport(handler)
    with httpx.Client(base_url="https://api.example", transport=transport) as http_client:
        namespace = Namespace(http_client, "team/a b", "belief system")
        assert namespace.acquisition_execution([], execute=True, review_before_admission=True)["summary"]["review_candidates"] == 1
        assert namespace.acquisition_review_candidates() == [{"candidate_id": "candidate/1"}]
        assert namespace.decide_acquisition_candidate("candidate/1", "approve", actor="ana", note="verified")["decision"]["status"] == "admitted"
        assert namespace.run_review_worker()["dry_run"] is True
        assert namespace.review_worker_runs() == [{"run_id": "run-1"}]

    assert requests[0].url.raw_path.decode().startswith("/v1/namespaces/team%2Fa%20b/acquisition/execute")
    assert json.loads(requests[0].content) ["review_before_admission"] is True
    assert json.loads(requests[0].content)["execute"] is True
    assert requests[2].url.raw_path.decode().endswith("/candidates/candidate%2F1/approve")
    assert json.loads(requests[2].content) == {"mode": "belief system", "actor": "ana", "note": "verified"}
    assert json.loads(requests[3].content) == {"execute": False, "limit": 25, "allowed_actions": [], "evaluator": "rules"}


def test_acquisition_review_sync_errors_are_propagated_and_invalid_actions_skip_transport():
    calls = 0

    def handler(_: httpx.Request) -> httpx.Response:
        nonlocal calls
        calls += 1
        return httpx.Response(503, json={"error": "unavailable"})

    with httpx.Client(base_url="https://api.example", transport=httpx.MockTransport(handler)) as http_client:
        namespace = Namespace(http_client, "ns", "general")
        with pytest.raises(httpx.HTTPStatusError):
            namespace.acquisition_review_candidates()
        with pytest.raises(ValueError, match="approve or reject"):
            namespace.decide_acquisition_candidate("candidate", "delete")
    assert calls == 1


def test_optional_bearer_token_propagates_to_top_level_and_review_requests():
    requests: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        return httpx.Response(200, json={"status": "ok", "dry_run": True})

    db = ContextDB("https://api.example", token="secret")
    db._client.close()
    db._client = httpx.Client(base_url="https://api.example", transport=httpx.MockTransport(handler), headers={"Authorization": "Bearer secret"})
    try:
        assert db.ping()["status"] == "ok"
        assert db.namespace("ns").run_review_worker()["dry_run"] is True
    finally:
        db.close()
    assert requests[0].headers["authorization"] == "Bearer secret"
    assert requests[1].headers["authorization"] == "Bearer secret"
    assert requests[1].headers["content-type"] == "application/json"


def test_acquisition_review_async_contract_and_errors():
    async def scenario() -> None:
        requests: list[httpx.Request] = []

        def handler(request: httpx.Request) -> httpx.Response:
            requests.append(request)
            if request.url.path.endswith("/candidates"):
                return httpx.Response(200, json={"candidates": []})
            if request.url.path.endswith("/runs"):
                return httpx.Response(200, json={"runs": []})
            if request.url.path.endswith("/reject"):
                return httpx.Response(503, json={"error": "unavailable"})
            if request.url.path.endswith("/cycle"):
                return httpx.Response(200, json={"dry_run": True})
            return httpx.Response(200, json={"summary": {"review_candidates": 1}})

        async with httpx.AsyncClient(base_url="https://api.example", transport=httpx.MockTransport(handler)) as http_client:
            namespace = AsyncNamespace(http_client, "a/b", "general")
            await namespace.acquisition_execution([], review_before_admission=True)
            assert await namespace.acquisition_review_candidates() == []
            assert (await namespace.run_review_worker())["dry_run"] is True
            assert await namespace.review_worker_runs() == []
            with pytest.raises(httpx.HTTPStatusError):
                await namespace.decide_acquisition_candidate("candidate/1", "reject")
            with pytest.raises(ValueError, match="approve or reject"):
                await namespace.decide_acquisition_candidate("candidate", "invalid")
        assert requests[0].url.raw_path.decode().startswith("/v1/namespaces/a%2Fb/acquisition/execute")
        assert json.loads(requests[0].content)["review_before_admission"] is True
        assert requests[-1].url.raw_path.decode().endswith("/candidates/candidate%2F1/reject")

    asyncio.run(scenario())


def test_parity_methods_and_budgeted_retrieve_escape_namespaces():
    requests: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        if request.url.path.endswith("/write"):
            return httpx.Response(200, json={"node_id": "n1", "admitted": True})
        if request.url.path.endswith("/retrieve"):
            return httpx.Response(
                200,
                json={
                    "results": [
                        {
                            "id": "n1",
                            "namespace": "team/a b",
                            "labels": ["Claim"],
                            "properties": {"text": "hello"},
                            "score": 0.9,
                            "score_breakdown": {"similarity": 0.4, "confidence": 0.3, "recency": 0.1, "utility": 0.1},
                        }
                    ],
                    "token_budget": 30,
                    "tokens_used": 10,
                    "counting_method": "char4_heuristic",
                    "omitted_count": 2,
                    "truncated": True,
                },
            )
        if request.url.path.endswith("/validate"):
            return httpx.Response(200, json={"node_id": "n1", "action": "validate", "confidence": 0.92, "utility": 0.5})
        if request.url.path.endswith("/query"):
            return httpx.Response(200, json={"results": []})
        if request.url.path.endswith("/belief-diff"):
            return httpx.Response(200, json={"conflicts": []})
        if request.url.path.endswith("/gdpr/erase"):
            return httpx.Response(200, json={"nodes_erased": 1})
        return httpx.Response(200, json={"status": "ok"})

    with httpx.Client(base_url="https://api.example", transport=httpx.MockTransport(handler)) as http_client:
        ns = Namespace(http_client, "team/a b", "general")
        w = ns.write(content="hello", source_id="s", valid_from="2026-01-01T00:00:00Z", mem_type="semantic", skip_dedup=True)
        assert w.admitted is True
        budgeted = ns.retrieve_budgeted(text="hello", max_tokens=30)
        assert budgeted.token_budget == 30
        assert budgeted.omitted_count == 2
        assert budgeted.truncated is True
        assert budgeted.results[0].score_breakdown.confidence == 0.3
        fb = ns.validate_claim("n1")
        assert fb.confidence == 0.92
        ns.query_dsl('search "hello" | top 5')
        ns.belief_diff(["n1"])
        ns.gdpr_erase(source_id="s", reason="user request")

    assert requests[0].url.raw_path.decode() == "/v1/namespaces/team%2Fa%20b/write"
    assert json.loads(requests[0].content)["skip_dedup"] is True
    assert requests[1].url.raw_path.decode() == "/v1/namespaces/team%2Fa%20b/retrieve"
    assert json.loads(requests[1].content)["max_tokens"] == 30
    assert requests[3].url.raw_path.decode() == "/v1/namespaces/team%2Fa%20b/query"
    assert requests[4].url.raw_path.decode().startswith("/v1/namespaces/team%2Fa%20b/belief-diff")
    assert requests[5].url.raw_path.decode() == "/v1/namespaces/team%2Fa%20b/gdpr/erase"


def test_v13_branches_provenance_audit_and_calibration():
    requests: list[httpx.Request] = []

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        path = request.url.path
        if path.endswith("/branches/exp-1/write"):
            return httpx.Response(200, json={"node_id": "b1", "admitted": True})
        if path.endswith("/branches/exp-1/retrieve"):
            return httpx.Response(200, json={"count": 1, "results": [{"id": "b1", "namespace": "ops", "labels": ["Claim"], "properties": {"text": "draft"}, "score": 0.8}]})
        if path.endswith("/branches/exp-1/diff"):
            return httpx.Response(200, json={"branch_id": "exp-1", "staged_count": 1, "conflicts": []})
        if path.endswith("/branches/exp-1/promote"):
            return httpx.Response(409, json={"promoted": False, "conflicts": [{"reason": "polarity"}]})
        if path.endswith("/branches/exp-1") and request.method == "DELETE":
            return httpx.Response(200, json={"discarded": 1, "branch_id": "exp-1"})
        if path.endswith("/audit/verify"):
            return httpx.Response(409, json={"valid": False, "broken_index": 2})
        if path.endswith("/calibration/fit"):
            return httpx.Response(200, json={"fitted": True, "brier_after": 0.12})
        if path.endswith("/calibration"):
            return httpx.Response(200, json={"fitted": True, "brier_after": 0.12})
        return httpx.Response(200, json={"node_id": "n1", "admitted": True})

    with httpx.Client(base_url="https://api.example", transport=httpx.MockTransport(handler)) as http_client:
        ns = Namespace(http_client, "ops", "general")
        ns.write(content="fact", source_id="s1", provenance={"agent_id": "a1", "tool_call_id": "tc-1"})
        bw = ns.branch_write("exp-1", content="draft", source_id="a1", provenance={"agent_id": "a1"})
        assert bw.node_id == "b1"
        assert len(ns.branch_retrieve("exp-1", text="draft")) == 1
        assert ns.branch_diff("exp-1")["staged_count"] == 1
        assert ns.branch_promote("exp-1")["promoted"] is False
        assert ns.branch_discard("exp-1", reason="abort")["discarded"] == 1
        assert ns.verify_audit_chain()["valid"] is False
        assert ns.fit_calibration()["fitted"] is True
        assert ns.calibration()["brier_after"] == 0.12

    assert json.loads(requests[0].content)["provenance"]["agent_id"] == "a1"
    assert requests[1].url.path == "/v1/namespaces/ops/branches/exp-1/write"
    assert requests[5].method == "DELETE"
    assert requests[6].url.path == "/v1/namespaces/ops/audit/verify"


def test_v17_enterprise_parity_and_oidc_token_provider():
    requests: list[httpx.Request] = []
    tokens = iter(["oidc-jwt-1", "oidc-jwt-2", "oidc-jwt-3", "oidc-jwt-4", "oidc-jwt-5", "oidc-jwt-6", "oidc-jwt-7", "oidc-jwt-8", "oidc-jwt-9", "oidc-jwt-10"])

    def handler(request: httpx.Request) -> httpx.Response:
        requests.append(request)
        path = request.url.path
        if path == "/v1/admin/keys" and request.method == "POST":
            return httpx.Response(201, json={"key": "cdb_1_secret", "record": {"id": "1"}})
        if path == "/v1/admin/keys" and request.method == "GET":
            return httpx.Response(200, json={"keys": [{"id": "1"}], "count": 1})
        if path == "/v1/admin/keys/1/revoke":
            return httpx.Response(200, json={"revoked": True})
        if path == "/v1/gdpr/public-keys":
            return httpx.Response(200, json={"keys": [{"kid": "k1"}]})
        if path == "/v1/gdpr/certificates/verify":
            return httpx.Response(200, json={"valid": True, "certificate_id": "cert-1"})
        if path == "/v1/admin/kms/rotate":
            return httpx.Response(200, json={"tenant": "acme", "new_key_version": 2})
        if path == "/v1/views/retrieve":
            return httpx.Response(200, json={"results": [{"id": "n1", "layer_namespace": "prod", "layer_weight": 1.5}]})
        if path.endswith("/policy") and request.method == "PUT":
            return httpx.Response(200, json={"configured": True, "policy": {"pii_redaction": True}})
        if path.endswith("/branches/rel/endorse"):
            return httpx.Response(200, json={"branch_id": "rel", "endorsement_count": 2})
        if path.endswith("/branches/rel/promote"):
            return httpx.Response(200, json={"promoted": True, "endorsement_count": 2})
        return httpx.Response(200, json={})

    with ContextDB(
        "https://api.example",
        token_provider=lambda: next(tokens),
        transport=httpx.MockTransport(handler),
    ) as client:
        assert client.create_api_key(tenant="acme", name="ci", permissions=["read"])["key"] == "cdb_1_secret"
        assert len(client.list_api_keys()) == 1
        assert client.revoke_api_key("1")["revoked"] is True
        assert client.gdpr_public_keys()["keys"][0]["kid"] == "k1"
        assert client.verify_gdpr_certificate({"certificate_id": "cert-1"})["valid"] is True
        assert client.rotate_kms_dek(tenant="acme", namespaces=["prod"])["new_key_version"] == 2
        view_res = client.retrieve_view([{"namespace": "prod", "weight": 1.5}], text="rollout", top_k=5)
        assert view_res["results"][0]["layer_namespace"] == "prod"
        ns = client.namespace("prod")
        assert ns.set_governance_policy({"pii_redaction": True})["configured"] is True
        assert ns.branch_endorse("rel", "agent-a", note="ok")["endorsement_count"] == 2
        assert ns.branch_promote("rel", required_quorum=2, queue_blocked_for_review=True)["promoted"] is True

    assert requests[0].headers["authorization"] == "Bearer oidc-jwt-1"
    assert requests[1].headers["authorization"] == "Bearer oidc-jwt-2"
    assert json.loads(requests[-1].content)["required_quorum"] == 2
    assert json.loads(requests[-1].content)["queue_blocked_for_review"] is True
