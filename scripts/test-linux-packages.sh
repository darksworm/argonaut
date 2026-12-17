#!/usr/bin/env bash
# Installs the amd64 apk, deb and rpm from a GoReleaser dist directory in
# clean containers and runs the installed binary.
#
# Usage: scripts/test-linux-packages.sh [dist-dir]   (default: dist)
# Build the packages first, for example:
#   goreleaser release --config .goreleaser.release.yml --snapshot --clean --skip=aur,nix,docker,homebrew
# Needs docker or podman; set CONTAINER_ENGINE to pick one.
set -euo pipefail

dist="$(cd "${1:-dist}" && pwd)"
engine="${CONTAINER_ENGINE:-$(command -v docker || command -v podman)}"

find_package() {
  local matches=("$dist"/argonaut_*_linux_amd64."$1")
  if [[ ${#matches[@]} -ne 1 || ! -f "${matches[0]}" ]]; then
    echo "expected exactly one argonaut_*_linux_amd64.$1 in $dist" >&2
    exit 1
  fi
  basename "${matches[0]}"
}

apk="$(find_package apk)"
deb="$(find_package deb)"
rpm="$(find_package rpm)"

failed=()
install_in() {
  local image="$1" command="$2"
  echo "== $image"
  if ! "$engine" run --rm -v "$dist:/dist:ro" "$image" sh -ec "$command"; then
    failed+=("$image")
  fi
}

install_in alpine:3.20 "apk add --no-network --allow-untrusted /dist/$apk && argonaut --version"
install_in alpine:3.24 "apk add --no-network --allow-untrusted /dist/$apk && argonaut --version"
install_in debian:13-slim "dpkg -i /dist/$deb && argonaut --version"
# The rpm is unsigned, and rpm 6 (Fedora 45) refuses unsigned packages by default.
install_in fedora:45 "rpm -i --nosignature /dist/$rpm && argonaut --version"

if [[ ${#failed[@]} -gt 0 ]]; then
  echo "install failed in: ${failed[*]}" >&2
  exit 1
fi
echo "all packages installed"
