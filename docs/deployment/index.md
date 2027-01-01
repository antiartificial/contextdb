---
title: Deployment
---

# Deployment

Run contextdb embedded (BadgerDB) for single-node local or sidecar workloads, in Standard mode (PostgreSQL 16+ with `pgvector` and `pg_trgm`) for durable server deployments, or in Scaled mode (`--mode scaled`) for multi-node horizontally scaled clusters.

| Deployment | Best for |
|:-----------|:---------|
| [Embedded](embedded) | Local development, sidecars, CLIs, tests |
| [Docker](docker) | Non-root container deployment with Compose or standalone |
| [Operations](operations) | Live health checks, `/healthz` / `/readyz`, vector repair, and snapshot CLI commands |
| [Backup Runbook](backup-runbook) | Scheduled snapshot export, checksummed manifests, restore preview, backup markers, and doctor verification |
| [Kubernetes](kubernetes) | Helm chart deployment with Secrets, probes, PrometheusRule alerts, and multi-replica Standard or Scaled mode |
