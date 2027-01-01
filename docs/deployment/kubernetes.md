---
title: Kubernetes
---

# Kubernetes (Helm)

contextdb ships a Helm chart for Kubernetes deployment.

## Install

```bash
helm install contextdb deploy/helm/contextdb
```

## Default configuration

The chart deploys contextdb in embedded mode with BadgerDB persistence:

```yaml
# values.yaml defaults
replicaCount: 1

image:
  repository: ghcr.io/antiartificial/contextdb
  tag: "" # defaults to Chart.AppVersion (3.0.1)
  pullPolicy: IfNotPresent

service:
  type: ClusterIP
  grpcPort: 7700
  restPort: 7701
  observePort: 7702

resources:
  requests:
    cpu: 100m
    memory: 128Mi
  limits:
    cpu: 500m
    memory: 512Mi

config:
  mode: "embedded"
  dataDir: "/data"
  logLevel: "info"
  logFormat: "json"
  maxBodyBytes: ""
  pgHnswDims: 0
  rateLimitRps: 0
  rateLimitBurst: 0
  otlpEndpoint: ""
  scaled:
    vectorEndpoint: ""
    readReplicaMaxLag: "5s"
    eventBusChannel: "contextdb_events"
  workers:
    enabled: false
    namespaces: ""

persistence:
  enabled: true
  size: 1Gi
  storageClass: ""
```

## With Postgres

Store credentials in a Kubernetes Secret (`existingSecret`) rather than plain values:

```yaml
# values-postgres.yaml
config:
  mode: "standard"

postgres:
  enabled: true
  existingSecret: "contextdb-db-credentials"
  existingSecretKey: "CONTEXTDB_DSN"

auth:
  existingSecret: "contextdb-auth-tokens"
  existingSecretKey: "CONTEXTDB_AUTH_TOKENS"

persistence:
  enabled: false  # not needed with Postgres
```

```bash
helm install contextdb deploy/helm/contextdb -f values-postgres.yaml
```

## Multi-node Scaled Mode

For horizontal multi-pod deployments with Postgres `LISTEN/NOTIFY` distributed SSE/gRPC event fan-out, lag-aware read-replica routing, lease-partitioned background workers, and optional external HTTP vector indexing, set `config.mode: "scaled"`:

```yaml
# values-scaled.yaml
replicaCount: 3

config:
  mode: "scaled"
  scaled:
    readReplicaMaxLag: "5s"
    eventBusChannel: "contextdb_events"
    vectorEndpoint: "" # optional external HTTPVectorIndex URL
  workers:
    enabled: true
    namespaces: "prod,agents"

postgres:
  enabled: true
  existingSecret: "contextdb-db-credentials"
  existingSecretKey: "CONTEXTDB_DSN"
  readExistingSecret: "contextdb-db-credentials"
  readExistingSecretKey: "CONTEXTDB_READ_DSN"

persistence:
  enabled: false
```

## Autoscaling

```yaml
config:
  mode: "standard"

autoscaling:
  enabled: true
  minReplicas: 2
  maxReplicas: 5
  targetCPUUtilization: 80
```

When autoscaling is enabled, the chart creates a HorizontalPodAutoscaler. Embedded mode uses a `Recreate` rollout strategy and fails template rendering if `replicaCount > 1` or `autoscaling.enabled` is set.

## Ingress

The chart routes Ingress traffic to the HTTP `rest` service port (7701):

```yaml
ingress:
  enabled: true
  className: "nginx"
  hosts:
    - host: contextdb.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: contextdb-tls
      hosts:
        - contextdb.example.com
```

## Production add-ons (TLS, PDB, NetworkPolicy, ServiceMonitor)

Enable optional day-2 Kubernetes resources in `values.yaml`:

```yaml
tls:
  enabled: true
  existingSecret: "contextdb-server-tls"

podDisruptionBudget:
  enabled: true
  minAvailable: 1

networkPolicy:
  enabled: true
  ingressNamespaces:
    - app-prod
    - monitoring

serviceMonitor:
  enabled: true
  interval: "30s"

prometheusRule:
  enabled: true
  retrievalErrorRateThreshold: 0.05
  ingestRejectionRateThreshold: 0.35
  latencyP95MsThreshold: 250
```

## Exposed ports

| Port | Protocol | Service name |
|:-----|:---------|:-------------|
| 7700 | gRPC | `contextdb-grpc` |
| 7701 | HTTP | `contextdb-rest` |
| 7702 | HTTP | `contextdb-observe` |

## Template rendering

Preview the generated manifests:

```bash
helm template contextdb deploy/helm/contextdb
```

## Lint

```bash
helm lint deploy/helm/contextdb
```

## values.yaml reference

| Key | Type | Default | Description |
|:----|:-----|:--------|:------------|
| `replicaCount` | int | `1` | Number of replicas |
| `image.repository` | string | `ghcr.io/antiartificial/contextdb` | Container image |
| `image.tag` | string | `latest` | Image tag |
| `image.pullPolicy` | string | `IfNotPresent` | Pull policy |
| `service.type` | string | `ClusterIP` | Service type |
| `service.grpcPort` | int | `7700` | gRPC port |
| `service.restPort` | int | `7701` | REST port |
| `service.observePort` | int | `7702` | Observe port |
| `resources.requests.cpu` | string | `100m` | CPU request |
| `resources.requests.memory` | string | `128Mi` | Memory request |
| `resources.limits.cpu` | string | `500m` | CPU limit |
| `resources.limits.memory` | string | `512Mi` | Memory limit |
| `config.mode` | string | `embedded` | Storage mode (`embedded`, `standard`, `scaled`) |
| `config.scaled.readReplicaMaxLag` | string | `5s` | Max replica lag before primary read failover |
| `config.scaled.vectorEndpoint` | string | `""` | External HTTP vector index URL (`scaled` mode) |
| `config.scaled.eventBusChannel` | string | `contextdb_events` | Postgres `LISTEN/NOTIFY` channel (`scaled` mode) |
| `prometheusRule.enabled` | bool | `false` | Enable Prometheus Operator SLO alert rules |
| `config.dataDir` | string | `/data` | BadgerDB directory |
| `config.logLevel` | string | `info` | Log level |
| `persistence.enabled` | bool | `true` | Enable PVC |
| `persistence.size` | string | `1Gi` | PVC size |
| `persistence.storageClass` | string | `""` | Storage class |
| `postgres.enabled` | bool | `false` | Enable Postgres |
| `postgres.dsn` | string | `""` | Postgres DSN |
| `autoscaling.enabled` | bool | `false` | Enable HPA |
| `autoscaling.minReplicas` | int | `1` | Min replicas |
| `autoscaling.maxReplicas` | int | `3` | Max replicas |
| `autoscaling.targetCPUUtilization` | int | `80` | CPU target % |
| `ingress.enabled` | bool | `false` | Enable Ingress |
