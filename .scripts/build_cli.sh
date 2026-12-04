#!/usr/bin/env bash
set -euo pipefail

# Builds a universal macOS archive into quack-cli/build/dist.
# The archive holds the binary, the license and the notices of the Go modules linked in.
# It needs macOS for lipo.

cd "$(dirname "$0")/.."

version=$(grep '^VERSION_NAME=' gradle.properties | cut -d= -f2)
dist="quack-cli/build/dist"
work="quack-cli/build/release"
rm -rf "$dist" "$work"
mkdir -p "$dist" "$work"

goLicenses="github.com/google/go-licenses/v2@v2.0.1"
noticesTemplate="$work/notices.tpl"
cat >"$noticesTemplate" <<'EOF'
# Third-party notices

{{ range . }}## {{ .Name }} {{ .Version }}

{{ .LicenseName }}

```
{{ .LicenseText }}
```

{{ end }}
EOF

function build {
  local binary=$1 os=$2 arch=$3 out=$4
  (cd quack-cli && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags "-X main.Version=$version" -o "../$out" "./cmd/$binary")
}

function package {
  local binary=$1 platform=$2 executable=$3
  local dir="$work/$binary-$version-$platform"
  mkdir -p "$dir"
  cp "$executable" "$dir/$binary"
  cp LICENSE.md "$dir/"
  cp "$work/$binary-notices.md" "$dir/THIRD_PARTY_NOTICES.md"
  tar -czf "$dist/$binary-$version-$platform.tar.gz" -C "$work" "$binary-$version-$platform"
}

binary=quack
(cd quack-cli && go run "$goLicenses" report "./cmd/$binary" --ignore github.com/duckduckgo/android-quack/quack-cli --template "../$noticesTemplate") >"$work/$binary-notices.md"

build "$binary" darwin arm64 "$work/$binary-darwin-arm64"
build "$binary" darwin amd64 "$work/$binary-darwin-amd64"
lipo -create -output "$work/$binary-macos" "$work/$binary-darwin-arm64" "$work/$binary-darwin-amd64"
package "$binary" macos "$work/$binary-macos"

ls -1 "$dist"
