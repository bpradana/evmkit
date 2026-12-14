#!/usr/bin/env bash
set -euo pipefail

version="${1:?Pass a release tag}"
platform="${2:?Pass a GOOS-GOARCH target}"
output="${3:?Pass an output directory}"

if [[ ! "$version" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  printf 'Expected a release tag like v0.1.0. Got %s.\n' "$version" >&2
  exit 1
fi

case "$platform" in
  linux-amd64|linux-arm64|darwin-amd64|darwin-arm64|windows-amd64|windows-arm64) ;;
  *)
    printf 'Unsupported release platform %s.\n' "$platform" >&2
    exit 1
    ;;
esac

os="${platform%-*}"
arch="${platform#*-}"
name="evmkit_${version}_${os}_${arch}"
staging="$(mktemp -d)"
trap 'rm -rf -- "$staging"' EXIT

mkdir -p "$output" "$staging/$name"
output="$(cd "$output" && pwd)"

extension=""
if [[ "$os" == windows ]]; then
  extension=".exe"
fi

for command in evmkit evmkit-vet; do
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags='-s -w' \
    -o "$staging/$name/$command$extension" "./cmd/$command"
done

cp LICENSE README.md "$staging/$name/"
syft scan "dir:$staging/$name" --source-name evmkit --source-version "$version" \
  -o "spdx-json=$output/$name.spdx.json"

if [[ "$os" == windows ]]; then
  (cd "$staging" && zip -q -r "$output/$name.zip" "$name")
else
  tar -C "$staging" -czf "$output/$name.tar.gz" "$name"
fi
