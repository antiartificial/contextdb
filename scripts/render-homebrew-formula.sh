#!/usr/bin/env bash
set -euo pipefail

# Render a Homebrew Formula/contextdb.rb from a release tag (e.g. v1.1.0)
# and a SHA256SUMS file containing the four platform release tarballs.
#
# Usage:
#   scripts/render-homebrew-formula.sh v1.1.0 dist/SHA256SUMS > dist/contextdb.rb

if [[ $# -ne 2 ]]; then
  echo "Usage: $0 <tag> <sha256sums-file>" >&2
  exit 2
fi

TAG="$1"
SUMS_FILE="$2"
VERSION="${TAG#v}"
REPO="${HOMEBREW_SOURCE_REPO:-antiartificial/contextdb}"

if [[ ! -f "$SUMS_FILE" ]]; then
  echo "SHA256SUMS file not found: $SUMS_FILE" >&2
  exit 1
fi

lookup_sha() {
  local filename="$1"
  local sha
  sha="$(awk -v f="$filename" '$2 == f || $2 == "*"f { print $1; exit }' "$SUMS_FILE")"
  if [[ -z "$sha" ]]; then
    echo "Missing checksum for $filename in $SUMS_FILE" >&2
    exit 1
  fi
  printf '%s' "$sha"
}

DARWIN_ARM64_SHA="$(lookup_sha "contextdb_${TAG}_darwin_arm64.tar.gz")"
DARWIN_AMD64_SHA="$(lookup_sha "contextdb_${TAG}_darwin_amd64.tar.gz")"
LINUX_ARM64_SHA="$(lookup_sha "contextdb_${TAG}_linux_arm64.tar.gz")"
LINUX_AMD64_SHA="$(lookup_sha "contextdb_${TAG}_linux_amd64.tar.gz")"

cat <<EOF
class Contextdb < Formula
  desc "Epistemic temporal graph-vector memory server for AI systems"
  homepage "https://github.com/${REPO}"
  version "${VERSION}"
  license "MIT"

  on_macos do
    if Hardware::CPU.arm?
      url "https://github.com/${REPO}/releases/download/${TAG}/contextdb_${TAG}_darwin_arm64.tar.gz"
      sha256 "${DARWIN_ARM64_SHA}"
    else
      url "https://github.com/${REPO}/releases/download/${TAG}/contextdb_${TAG}_darwin_amd64.tar.gz"
      sha256 "${DARWIN_AMD64_SHA}"
    end
  end

  on_linux do
    if Hardware::CPU.arm?
      url "https://github.com/${REPO}/releases/download/${TAG}/contextdb_${TAG}_linux_arm64.tar.gz"
      sha256 "${LINUX_ARM64_SHA}"
    else
      url "https://github.com/${REPO}/releases/download/${TAG}/contextdb_${TAG}_linux_amd64.tar.gz"
      sha256 "${LINUX_AMD64_SHA}"
    end
  end

  def install
    bin.install Dir["contextdb*"].first => "contextdb"
  end

  test do
    assert_match "contextdb ${VERSION}", shell_output("#{bin}/contextdb version")
  end
end
EOF
