"""Contract tests for LangGraph, LlamaIndex, and SSE streaming helpers."""

from __future__ import annotations

import asyncio
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from contextdb import AsyncContextDB, ContextDB
from contextdb.adapters import (
    ContextDBLangGraphStore,
    ContextDBLlamaIndexMemory,
    ContextDBLlamaIndexRetriever,
)


class _MockContextDBHandler(BaseHTTPRequestHandler):
    def log_message(self, format: str, *args: object) -> None:  # noqa: A002
        return

    def _send_json(self, payload: dict) -> None:
        raw = json.dumps(payload).encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self) -> None:  # noqa: N802
        if "/events/stream" in self.path:
            body = (
                ": connected\n\n"
                'id: ev-1\nevent: conflict_detected\ndata: {"id":"ev-1","type":"conflict_detected","namespace":"chat"}\n\n'
            ).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
            return
        self.send_response(404)
        self.end_headers()

    def do_POST(self) -> None:  # noqa: N802
        length = int(self.headers.get("Content-Length", "0"))
        _ = self.rfile.read(length) if length > 0 else b""
        if self.path.endswith("/write"):
            self._send_json({"node_id": "n-1", "admitted": True})
            return
        if self.path.endswith("/retrieve"):
            self._send_json(
                {
                    "count": 1,
                    "token_budget": 120,
                    "tokens_used": 18,
                    "counting_method": "estimated",
                    "omitted_count": 0,
                    "truncated": False,
                    "results": [
                        {
                            "id": "n-1",
                            "namespace": "team/agent",
                            "labels": ["LangGraphMemory"],
                            "properties": {
                                "content": "Deploy freezes on Fridays",
                                "role": "user",
                                "source_id": "langgraph",
                                "lg_key": "deploy-policy",
                            },
                            "score": 0.91,
                            "confidence_score": 0.9,
                        }
                    ],
                }
            )
            return
        if self.path.endswith("/useful"):
            self._send_json({"node_id": "n-1", "action": "useful", "utility": 0.95})
            return
        self.send_response(404)
        self.end_headers()


def _start_server() -> tuple[ThreadingHTTPServer, str]:
    srv = ThreadingHTTPServer(("127.0.0.1", 0), _MockContextDBHandler)
    t = threading.Thread(target=srv.serve_forever, daemon=True)
    t.start()
    host, port = srv.server_address
    return srv, f"http://{host}:{port}"


def test_langgraph_sync_and_async_adapters() -> None:
    srv, base_url = _start_server()
    try:
        with ContextDB(base_url) as db:
            store = ContextDBLangGraphStore(db)
            nid = store.put(("team", "agent"), "deploy-policy", {"content": "Deploy freezes on Fridays"})
            assert nid == "n-1"
            items = store.search(("team", "agent"), query="Friday deploy", limit=5, max_tokens=120)
            assert len(items) == 1
            assert items[0].key == "deploy-policy"
            assert items[0].confidence == 0.9

        async def _run_async() -> None:
            async with AsyncContextDB(base_url) as adb:
                astore = ContextDBLangGraphStore(adb)
                anid = await astore.aput(("team", "agent"), "deploy-policy", {"content": "Deploy freezes on Fridays"})
                assert anid == "n-1"
                aitems = await astore.asearch(("team", "agent"), query="Friday deploy", limit=5, max_tokens=120)
                assert len(aitems) == 1
                assert aitems[0].value["content"] == "Deploy freezes on Fridays"

        asyncio.run(_run_async())
    finally:
        srv.shutdown()
        srv.server_close()


def test_llamaindex_and_sse_stream_events() -> None:
    srv, base_url = _start_server()
    try:
        with ContextDB(base_url) as db:
            retriever = ContextDBLlamaIndexRetriever(db, "chat", max_tokens=400)
            nodes = retriever.retrieve("deploy strategy")
            assert len(nodes) == 1
            assert nodes[0].get_content() == "Deploy freezes on Fridays"

            mem = ContextDBLlamaIndexMemory(db, "chat", token_limit=400)
            mid = mem.put("user", "Deploy freezes on Fridays")
            assert mid == "n-1"
            msgs = mem.get("deploy strategy")
            assert msgs[0]["role"] == "user"
            mem.mark_useful(mid)

        async def _run_stream() -> list[dict]:
            out: list[dict] = []
            async with AsyncContextDB(base_url) as adb:
                ns = adb.namespace("chat")
                async for ev in ns.stream_events(types=["conflict_detected"]):
                    out.append(ev)
            return out

        events = asyncio.run(_run_stream())
        assert len(events) == 1
        assert events[0]["type"] == "conflict_detected"
    finally:
        srv.shutdown()
        srv.server_close()


def test_crewai_and_pydantic_ai_adapters() -> None:
    import httpx
    from contextdb.adapters import ContextDBCrewAIMemory, ContextDBPydanticAIMemory

    def handler(req: httpx.Request) -> httpx.Response:
        if req.url.path.endswith("/write"):
            return httpx.Response(200, json={"node_id": "n-9", "admitted": True})
        if req.url.path.endswith("/retrieve"):
            return httpx.Response(
                200,
                json={
                    "results": [{"id": "n-9", "namespace": "crewai", "labels": ["Claim"], "properties": {"text": "Use blue-green"}, "score": 0.91, "confidence_score": 0.9}],
                    "token_budget": 1200,
                    "tokens_used": 12,
                },
            )
        if req.url.path.endswith("/gdpr/erase"):
            return httpx.Response(200, json={"NodesRetracted": 1})
        return httpx.Response(200, json={"results": []})

    with ContextDB("https://api.example", transport=httpx.MockTransport(handler)) as db:
        crew = ContextDBCrewAIMemory(db, namespace="crewai")
        assert crew.save("Use blue-green", {"env": "prod"}, agent="planner") == "n-9"
        found = crew.search("blue-green", limit=3, score_threshold=0.5)
        assert len(found) == 1 and found[0]["context"] == "Use blue-green"
        assert crew.reset()["NodesRetracted"] == 1

        pai = ContextDBPydanticAIMemory(db, namespace="pydantic-ai")
        assert len(pai.as_tools()) == 2
        assert pai.remember("Use blue-green")["node_id"] == "n-9"
        recalled = pai.recall("blue-green")
        assert recalled["items"][0]["text"] == "Use blue-green"
