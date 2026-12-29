# contextdb Python SDK

Sync and async Python REST client for [contextdb](https://github.com/antiartificial/contextdb).

## Install

```bash
pip install contextdb
```

## Usage

```python
from contextdb import ContextDB

with ContextDB("http://127.0.0.1:7701", token="acme:write:secret") as db:
    ns = db.namespace("my-app", mode="general")
    ns.write(
        content="Service alpha enforces TLS 1.3",
        source_id="ops:runbook",
        labels=["Security"],
    )
    results = ns.retrieve(text="TLS 1.3", top_k=5)
    for r in results:
        print(f"{r.score:.3f} {r.properties.get('text')}")
```
