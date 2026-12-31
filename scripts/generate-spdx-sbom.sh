#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-dev}"
OUT_PATH="${2:-dist/contextdb_${VERSION}.spdx.json}"
SHA_FILE="${3:-}"

mkdir -p "$(dirname "${OUT_PATH}")"

python3 - "${VERSION}" "${OUT_PATH}" "${SHA_FILE}" <<'PY'
import datetime
import hashlib
import json
import os
import subprocess
import sys

version = sys.argv[1]
out_path = sys.argv[2]
sha_file = sys.argv[3] if len(sys.argv) > 3 else ""

gomod = json.loads(subprocess.check_output(["go", "mod", "edit", "-json"], text=True))
main_path = (gomod.get("Module") or {}).get("Path", "github.com/antiartificial/contextdb")
main_spdx_id = "SPDXRef-Package-contextdb"

packages = [{
    "SPDXID": main_spdx_id,
    "name": main_path,
    "versionInfo": version,
    "downloadLocation": f"https://{main_path}",
    "filesAnalyzed": False,
    "externalRefs": [{
        "referenceCategory": "PACKAGE-MANAGER",
        "referenceType": "purl",
        "referenceLocator": f"pkg:golang/{main_path}@{version}",
    }],
}]
relationships = []

for i, req in enumerate(gomod.get("Require") or []):
    path = req.get("Path", "")
    ver = req.get("Version", "0.0.0")
    safe = "".join(c if c.isalnum() or c in ".-" else "-" for c in f"{path}-{ver}")
    spdx_id = f"SPDXRef-Module-{i}-{safe[:48]}"
    packages.append({
        "SPDXID": spdx_id,
        "name": path,
        "versionInfo": ver,
        "downloadLocation": f"https://{path}" if "." in path else "NOASSERTION",
        "filesAnalyzed": False,
        "externalRefs": [{
            "referenceCategory": "PACKAGE-MANAGER",
            "referenceType": "purl",
            "referenceLocator": f"pkg:golang/{path}@{ver}",
        }],
    })
    relationships.append({
        "spdxElementId": main_spdx_id,
        "relationshipType": "DEPENDS_ON",
        "relatedSpdxElement": spdx_id,
    })

if sha_file and os.path.isfile(sha_file):
    with open(sha_file, "r", encoding="utf-8") as fh:
        for j, line in enumerate(fh):
            parts = line.strip().split()
            if len(parts) >= 2:
                digest, fname = parts[0], parts[1].lstrip("*")
                art_id = f"SPDXRef-Artifact-{j}"
                packages.append({
                    "SPDXID": art_id,
                    "name": fname,
                    "versionInfo": version,
                    "downloadLocation": f"https://github.com/antiartificial/contextdb/releases/download/{version}/{fname}",
                    "filesAnalyzed": False,
                    "checksums": [{"algorithm": "SHA256", "checksumValue": digest}],
                })
                relationships.append({
                    "spdxElementId": art_id,
                    "relationshipType": "GENERATED_FROM",
                    "relatedSpdxElement": main_spdx_id,
                })

now = datetime.datetime.now(datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
doc = {
    "spdxVersion": "SPDX-2.3",
    "dataLicense": "CC0-1.0",
    "SPDXID": "SPDXRef-DOCUMENT",
    "name": f"contextdb-{version}",
    "documentNamespace": f"https://github.com/antiartificial/contextdb/spdx/{version}/{hashlib.sha256(version.encode()).hexdigest()[:12]}",
    "creationInfo": {
        "created": now,
        "creators": ["Tool: contextdb-spdx-generator"],
    },
    "documentDescribes": [main_spdx_id],
    "packages": packages,
    "relationships": relationships,
}

with open(out_path, "w", encoding="utf-8") as out:
    json.dump(doc, out, indent=2)
    out.write("\n")
print(f"Wrote SPDX 2.3 SBOM ({len(packages)} packages) to {out_path}")
PY
