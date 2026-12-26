#!/bin/sh
# Builds the program for run.mjs: the same, except that its web view can be
# driven from outside. The program that people get refuses that.
set -eu
cd "$(dirname "$0")/../.."
name=github.com/wailsapp/go-webview2
line='webviewloader.WithAdditionalBrowserArguments(additionalBrowserArgs),'
t=$(mktemp -d)
trap 'chmod -R u+w "$t"; rm -rf "$t"' EXIT
cp -r "$(go list -m -f '{{.Dir}}' $name)" "$t/view"
chmod -R u+w "$t/view"
file=$t/view/pkg/edge/create_env_go.go
grep -qF "$line" "$file" || { echo "$name has changed, look at $file" >&2; exit 1; }
sed 's/WithAdditionalBrowserArguments(additionalBrowserArgs)/WithAdditionalBrowserArguments(additionalBrowserArgs + " --remote-debugging-port=9333")/' "$file" > "$t/new.go"
mv "$t/new.go" "$file"
cp go.mod go.sum "$t/"
go mod edit -replace "$name=$t/view" "$t/go.mod"
# The window job runs this test binary beside the shipped fixed runtime.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOFLAGS=-modfile=$t/go.mod \
  go build -trimpath -tags desktop,production,wv2runtime.error \
  -ldflags '-s -w -H windowsgui -X main.bundled=1' \
  -o dist/gigaputty-0.0.1-windows-amd64/GigaPuTTY.exe ./cmd/gigaputty
