#!/bin/sh
set -eu

REPO="pinedamg/orchestrAR"
VERSION="${ORCHESTRAR_VERSION:-latest}"

detect_os() {
  case "$(uname -s)" in
    Linux*) echo "linux" ;;
    Darwin*) echo "darwin" ;;
    *) echo "Unsupported OS: $(uname -s)" >&2; exit 1 ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64) echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *) echo "Unsupported architecture: $(uname -m)" >&2; exit 1 ;;
  esac
}

sha256_check() {
  file="$1"
  expected="$2"
  if command -v sha256sum >/dev/null 2>&1; then
    actual="$(sha256sum "$file" | awk '{print $1}')"
  elif command -v shasum >/dev/null 2>&1; then
    actual="$(shasum -a 256 "$file" | awk '{print $1}')"
  else
    echo "WARNING: sha256sum/shasum not found; skipping checksum verification" >&2
    return 0
  fi
  if [ "$actual" != "$expected" ]; then
    echo "ERROR: SHA-256 mismatch for $file (expected $expected, got $actual)" >&2
    exit 1
  fi
}

fallback_go_install() {
  if ! command -v go >/dev/null 2>&1; then
    echo "ERROR: No release artifact available and Go is not installed." >&2
    echo "Install Go 1.27+ or check https://github.com/${REPO}/releases" >&2
    exit 1
  fi
  if [ -f "./go.mod" ] && [ -d "./cmd/orchestrar" ]; then
    echo "Building orchestrAR from local source..."
    tmp_bin="$(mktemp)"
    trap 'rm -f "$tmp_bin"' EXIT
    CGO_ENABLED=0 go build -o "$tmp_bin" ./cmd/orchestrar
    "$tmp_bin" install
    return 0
  fi
  echo "Installing orchestrAR via go install (github.com/${REPO}/cmd/orchestrar@main)..."
  go install "github.com/${REPO}/cmd/orchestrar@main"
  gobin="$(go env GOBIN)"
  if [ -z "$gobin" ]; then
    gobin="$(go env GOPATH)/bin"
  fi
  "${gobin}/orchestrar" install
}

main() {
  if [ "${ORCHESTRAR_LOCAL:-0}" = "1" ]; then
    if [ -x "./bin/orchestrar" ]; then
      ./bin/orchestrar install
      exit 0
    fi
    fallback_go_install
    exit 0
  fi

  os="$(detect_os)"
  arch="$(detect_arch)"
  if [ "$VERSION" = "latest" ]; then
    tag="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1 || true)"
  else
    tag="$VERSION"
  fi

  if [ -z "$tag" ]; then
    echo "No GitHub Release found for ${REPO}; falling back to Go install." >&2
    fallback_go_install
    exit 0
  fi

  ver="${tag#v}"
  archive="orchestrar_${ver}_${os}_${arch}.tar.gz"
  base_url="https://github.com/${REPO}/releases/download/${tag}"
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "$tmpdir"' EXIT

  if ! curl -fsSL "${base_url}/${archive}" -o "${tmpdir}/${archive}" 2>/dev/null; then
    echo "Release asset ${archive} not found; falling back to Go install." >&2
    fallback_go_install
    exit 0
  fi
  curl -fsSL "${base_url}/checksums.txt" -o "${tmpdir}/checksums.txt"
  expected="$(awk -v f="$archive" '$2 == f || $2 == "*"f {print $1}' "${tmpdir}/checksums.txt" | head -n 1)"
  if [ -n "$expected" ]; then
    sha256_check "${tmpdir}/${archive}" "$expected"
  else
    echo "ERROR: ${archive} missing from checksums.txt" >&2
    exit 1
  fi

  tar -xzf "${tmpdir}/${archive}" -C "$tmpdir"
  "${tmpdir}/bin/orchestrar" install
}

main "$@"
