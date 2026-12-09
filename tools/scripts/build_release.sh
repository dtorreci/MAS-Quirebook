#!/usr/bin/env bash
set -euo pipefail

# Cross-compile zero-dependency quirebook-push binaries for Linux, macOS, and Windows (amd64 + arm64)
# and generate SHA256SUMS.txt for GitHub Release publication.
#
# Usage:
#   ./tools/scripts/build_release.sh [version] [out_dir]
# Example:
#   ./tools/scripts/build_release.sh v1.0.0

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOOLS_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
VERSION="${1:-v1.0.0}"
OUT_DIR="${2:-${TOOLS_DIR}/dist/${VERSION}}"

mkdir -p "${OUT_DIR}"
OUT_DIR="$(cd "${OUT_DIR}" && pwd)"
rm -f "${OUT_DIR}"/quirebook-push_* "${OUT_DIR}/SHA256SUMS.txt"

echo "Building quirebook-push ${VERSION} with $(go version)..."
(cd "${TOOLS_DIR}" && go test ./...)

TARGETS=(
  "linux amd64"
  "linux arm64"
  "darwin amd64"
  "darwin arm64"
  "windows amd64"
  "windows arm64"
)

for target in "${TARGETS[@]}"; do
  read -r goos goarch <<< "${target}"
  ext=""
  if [[ "${goos}" == "windows" ]]; then
    ext=".exe"
  fi
  out_name="quirebook-push_${goos}_${goarch}${ext}"
  echo "  • ${goos}/${goarch} -> ${out_name}"
  (
    cd "${TOOLS_DIR}"
    CGO_ENABLED=0 GOOS="${goos}" GOARCH="${goarch}" \
      go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o "${OUT_DIR}/${out_name}" ./cmd/quirebook-push
  )
done

(
  cd "${OUT_DIR}"
  sha256sum quirebook-push_* > SHA256SUMS.txt
)

echo ""
echo "Release artifacts ready in ${OUT_DIR}:"
ls -lh "${OUT_DIR}"
echo ""
cat "${OUT_DIR}/SHA256SUMS.txt"
