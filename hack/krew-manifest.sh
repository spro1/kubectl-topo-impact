#!/bin/sh
# Prints the krew manifest for a release: hack/krew-manifest.sh VERSION dist/checksums.txt
set -eu
v=$1 sums=$2
cat <<EOF
apiVersion: krew.googlecontainertools.github.com/v1alpha2
kind: Plugin
metadata:
  name: topo-impact
spec:
  version: v$v
  homepage: https://github.com/spro1/kubectl-topo-impact
  shortDescription: Show why resources connect and what breaks
  description: |
    Builds a relationship graph of a cluster or of manifest files where every
    edge records the field it came from and whether its target exists.

    - impact: dry-run deleting, changing or losing a resource and list what is
      affected, with severity, reason and path
    - check: find broken references (missing ConfigMaps, Secrets, Services,
      cross-namespace routes without a ReferenceGrant) and exit 1 for CI
    - serve: local read-only web UI on 127.0.0.1

    Only needs list (and watch, for live updates); Secrets are not read.
  platforms:
EOF
for p in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64; do
  os=${p%/*} arch=${p#*/} ext=tar.gz exe=
  [ "$os" = windows ] && ext=zip exe=.exe
  n=kubectl-topo_impact_${v}_${os}_${arch}
  sha=$(awk -v f="$n.$ext" '$2 == f { print $1 }' "$sums")
  [ -n "$sha" ] || { echo "no checksum for $n.$ext in $sums" >&2; exit 1; }
  cat <<EOF
  - selector:
      matchLabels:
        os: $os
        arch: $arch
    uri: https://github.com/spro1/kubectl-topo-impact/releases/download/v$v/$n.$ext
    sha256: $sha
    files:
      - from: $n/kubectl-topo_impact$exe
        to: .
      - from: $n/LICENSE
        to: .
    bin: kubectl-topo_impact$exe
EOF
done
