#!/usr/bin/env bash
# Run the doorward browser end-to-end suite (Playwright for Go).
#
# Installs the pinned Playwright CLI, its driver and Chromium (with OS
# dependencies on CI), then runs the tagged e2e tests in ./e2e. The version is
# read from e2e/go.mod so the CLI always matches the module under test. No
# system Node.js or npm is needed: the pinned module downloads its own Node.js
# runtime and driver. Only loopback ports allocated by the test harness are
# used; port 80, pm2 and the live services are untouched.
#
# Set SKIP_INSTALL=1 to reuse an already installed driver and browser.
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
e2e_dir="$repo_root/e2e"
go_mod="$e2e_dir/go.mod"

version="$(sed -n 's|.*github\.com/mxschmitt/playwright-go \(v[^ ]*\).*|\1|p' "$go_mod" | head -n1)"
if [[ -z "$version" ]]; then
    echo "e2e: could not read the playwright-go version from $go_mod" >&2
    exit 1
fi

install_args=(install chromium)
if [[ -n "${CI:-}" || -n "${GITHUB_ACTIONS:-}" ]]; then
    install_args=(install --with-deps chromium)
fi

cd "$e2e_dir"

if [[ -z "${SKIP_INSTALL:-}" ]]; then
    echo "e2e: installing Playwright $version driver and Chromium (idempotent)..."
    go run "github.com/mxschmitt/playwright-go/cmd/playwright@${version}" "${install_args[@]}"
fi

echo "e2e: running doorward e2e suite..."
go test -tags=e2e -count=1 -v ./...
