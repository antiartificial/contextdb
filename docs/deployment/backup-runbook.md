---
title: Backup Runbook
---

# Backup Runbook

This runbook wires `contextdb snapshot export`, checksummed manifest verification, dry-run restore preview, backup markers, optional object-store uploads, and `contextdb doctor` checks into one repeatable backup workflow.

## Daily Flow

Use one timestamped backup file per namespace and a stable marker path that `contextdb doctor` can check:

```bash
export CONTEXTDB_DATA_DIR=/var/lib/contextdb
export CONTEXTDB_NAMESPACE=my-app
export CONTEXTDB_BACKUP_DIR=/var/backups/contextdb
export CONTEXTDB_BACKUP_MARKER=/var/lib/contextdb/.last-backup
export CONTEXTDB_REST_URL=http://localhost:7701

mkdir -p "$CONTEXTDB_BACKUP_DIR"
backup="$CONTEXTDB_BACKUP_DIR/${CONTEXTDB_NAMESPACE}-$(date -u +%Y%m%dT%H%M%SZ).ndjson"
manifest="${backup%.ndjson}.manifest.json"

contextdb snapshot export \
  --namespace "$CONTEXTDB_NAMESPACE" \
  --out "$backup" \
  --backup-marker "$CONTEXTDB_BACKUP_MARKER" \
  --manifest "$manifest"

contextdb snapshot verify \
  --manifest "$manifest" \
  --in "$backup" \
  --report

contextdb snapshot import \
  --namespace "${CONTEXTDB_NAMESPACE}-restore-preview" \
  --in "$backup" \
  --dry-run \
  --report

contextdb doctor \
  --url "$CONTEXTDB_REST_URL" \
  --backup-marker "$CONTEXTDB_BACKUP_MARKER" \
  --max-backup-age 24h
```

The marker and artifact manifest are written only after export succeeds. Pass `--since <RFC3339>` on `snapshot export` for incremental delta backups, or `--upload-url` / `--download-url` for direct S3/GCS presigned object transfers.

## Artifact Manifest Verification

When `--manifest` is set, export writes a checksummed JSON sidecar next to the backup:

```json
{
  "schema_version": 1,
  "namespace": "my-app",
  "backup_file": "my-app-20270101T031500Z.ndjson",
  "backup_bytes": 12345,
  "checksum_sha256": "...",
  "created_at": "2027-01-01T03:15:00Z",
  "contextdb_version": "3.0.2",
  "backup_marker": "/var/lib/contextdb/.last-backup",
  "records": {
    "lines": 42,
    "nodes": 31,
    "edges": 8,
    "sources": 3
  }
}
```

Keep the manifest alongside the NDJSON file when copying backups off-host and verify it before restoring:

```bash
contextdb snapshot verify \
  --manifest "$manifest" \
  --in "$backup" \
  --report
```

## Scheduling (`launchd` and `systemd`)

On macOS (`launchd`):

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.contextdb.backup</string>
  <key>ProgramArguments</key>
  <array>
    <string>/usr/local/bin/contextdb-backup</string>
  </array>
  <key>StartCalendarInterval</key>
  <dict>
    <key>Hour</key>
    <integer>3</integer>
    <key>Minute</key>
    <integer>15</integer>
  </dict>
</dict>
</plist>
```

On Linux (`systemd`):

```ini
[Unit]
Description=contextdb namespace backup

[Service]
Type=oneshot
ExecStart=/usr/local/bin/contextdb-backup
```

```ini
[Unit]
Description=Run contextdb namespace backup daily

[Timer]
OnCalendar=*-*-* 03:15:00
Persistent=true

[Install]
WantedBy=timers.target
```

## Retention

Keep recent local backups, off-host object-store copies (with lifecycle policies in S3/GCS), and the latest marker file. Prune aged local snapshots after verifying off-host replication:

```bash
find "$CONTEXTDB_BACKUP_DIR" \
  \( -name "${CONTEXTDB_NAMESPACE}-*.ndjson" -o -name "${CONTEXTDB_NAMESPACE}-*.manifest.json" \) \
  -mtime +14 \
  -delete
```
