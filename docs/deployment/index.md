---
title: Deployment
---

# Deployment

Run contextdb embedded (BadgerDB) for single-node local or sidecar workloads, or in Standard mode (PostgreSQL 16+ with `pgvector` and `pg_trgm`) for multi-replica production deployments.

| Deployment | Best for |
|:-----------|:---------|
| [Embedded](embedded) | Local development, sidecars, CLIs, tests |
| [Docker](docker) | Non-root container deployment with Compose or standalone |
| [Operations](operations) | Live health checks, `/healthz` / `/readyz`, and operational CLI commands |
| [Backup Runbook](backup-runbook) | Scheduled snapshot export, restore preview, backup marker, doctor verification, and catalog repair closure |
| [Kubernetes](kubernetes) | Helm chart deployment with Secrets, probes, and multi-replica Postgres mode |
