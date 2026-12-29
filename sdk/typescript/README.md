# contextdb TypeScript SDK

TypeScript and Node.js ESM client for [contextdb](https://github.com/antiartificial/contextdb).

## Install

```bash
npm install contextdb
```

## Usage

```ts
import { ContextDB } from 'contextdb';

const db = new ContextDB('http://127.0.0.1:7701', {
  token: process.env.CONTEXTDB_TOKEN,
});

const ns = db.namespace('my-app', 'general');
await ns.write({
  content: 'Service alpha enforces TLS 1.3',
  sourceId: 'ops:runbook',
  labels: ['Security'],
});

const results = await ns.retrieve({ text: 'TLS 1.3', topK: 5 });
for (const r of results) {
  console.log(r.score.toFixed(3), r.properties.text);
}
```
