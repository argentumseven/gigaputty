#!/bin/sh
# CI maintenance only. Never run by the application or a packaged binary.
set -eu
for entry in 'golang.org/x/crypto internal/xssh' 'github.com/wailsapp/go-webview2 internal/webview2'
do
  module=${entry% *}
  fork=${entry#* }
  version=$(awk -v module="$module" '$1 == module {print $2; exit}' go.mod)
  test -n "$version" && grep -Fq "$version" "$fork/FORK.md" || {
    echo "$fork base in FORK.md differs from $module $version. Review the upstream diff." >&2
    exit 1
  }
  test -s "$fork/LICENSE"
  echo "$fork tracks $module $version"
  if [ "${1:-}" = --updates ]; then
    if latest=$(go list -m -f '{{.Version}}' "$module@latest"); then
      if [ "$latest" != "$version" ]; then
        echo "::notice::Review $module $latest against the recorded $fork base $version"
      fi
    else
      echo "::warning::Could not query upstream for $module"
    fi
  fi
done
