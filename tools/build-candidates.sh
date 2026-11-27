#!/usr/bin/env bash
# Build only into an explicitly new directory. No engines, installers or models.
set -euo pipefail
if [[ $# != 1 && $# != 3 ]]; then printf 'Usage: %s NEW_OUTPUT_DIRECTORY [--platform all|linux-amd64|windows-amd64]\n' "$0" >&2; exit 2; fi
platform=all
if [[ $# == 3 ]]; then
  if [[ $2 != --platform ]]; then printf 'Expected --platform.\n' >&2; exit 2; fi
  platform=$3
fi
case "$platform" in
  all|linux-amd64) ;;
  windows-amd64) if [[ -z ${WINDOWS_CC:-} ]]; then printf 'Windows-only build requires WINDOWS_CC.\n' >&2; exit 2; fi ;;
  *) printf 'Unsupported platform.\n' >&2; exit 2 ;;
esac
root=$(cd "$(dirname "$0")/.." && pwd)
output=$1
if [[ -e "$output" ]]; then printf 'Output must not already exist.\n' >&2; exit 2; fi
mkdir -p "$output"
output=$(cd "$output" && pwd)
cd "$root"
if [[ -z ${MODELDOCK_PRIVATE_TERMS:-} && -f private/public-exclusions.txt ]]; then
  export MODELDOCK_PRIVATE_TERMS="$root/private/public-exclusions.txt"
fi
python3 tools/check-public-content.py --source "$root"
npm --prefix webui run type-check
npm --prefix webui run build
version=${MODELDOCK_VERSION:-0.1.0-integration-r4-portable2}
commit=$(git rev-parse --verify HEAD 2>/dev/null || printf 'unknown')
built=${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
flags="-s -w -X main.version=$version -X main.commitHash=$commit -X main.buildTime=$built"
if [[ $platform != windows-amd64 ]]; then
  CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "$flags" -o "$output/modeldock-linux-amd64" ./cmd/server
  python3 tools/check-public-content.py --file "$output/modeldock-linux-amd64"
fi
if [[ $platform != linux-amd64 && -n ${WINDOWS_CC:-} ]]; then
  CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC="$WINDOWS_CC" go build -trimpath -buildvcs=false -ldflags "$flags -extldflags=-static" -o "$output/modeldock-windows-amd64.exe" ./cmd/server
  python3 tools/check-public-content.py --file "$output/modeldock-windows-amd64.exe"
fi
printf 'Built candidates only; target runtime acceptance is separate.\n'
