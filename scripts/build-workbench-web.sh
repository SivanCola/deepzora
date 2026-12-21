#!/usr/bin/env bash
# Build the shared Rust workbench UI to a size-optimized Web bundle using the
# pinned Rune web-build pipeline. Requires Rust toolchain 1.99.1 + wasm target.
set -euo pipefail

repo=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
rune_src=${RUNE_SOURCE:-/tmp/rune-ref}
out=${OUT:-target/wp-14-web-release}
case "$out" in
  /*) ;;
  *) out="$repo/desktop-rust/$out" ;;
esac

if [[ ! -x "$rune_src/scripts/web-build.sh" ]]; then
  echo "Rune web-build.sh not found at $rune_src/scripts/web-build.sh (set RUNE_SOURCE)" >&2
  exit 2
fi

py=${RUNE_WEB_PYTHON:-}
if [[ -z "$py" ]]; then
  for candidate in python3.13 python3.12 python3.11 python3; do
    if command -v "$candidate" >/dev/null 2>&1 && "$candidate" -c 'import sys; raise SystemExit(0 if sys.version_info >= (3, 11) else 1)' 2>/dev/null; then
      py=$candidate
      break
    fi
  done
fi
if [[ -z "$py" ]]; then
  echo "web-build.sh needs Python 3.11+ (set RUNE_WEB_PYTHON)" >&2
  exit 2
fi

tmpbin=$(mktemp -d)
trap 'rm -rf "$tmpbin"' EXIT
ln -s "$(command -v "$py")" "$tmpbin/python3"
export PATH="$tmpbin:$PATH"
unset CARGO_NET_OFFLINE || true
cd "$repo/desktop-rust"
"$rune_src/scripts/web-build.sh" deepzora-workbench-ui --size --out "$out"

for f in index.html app.js app_bg.wasm assets.json; do
  if [[ ! -s "$out/$f" ]]; then
    echo "missing web build artifact $out/$f" >&2
    exit 1
  fi
done
if [[ "$(head -c 4 "$out/app_bg.wasm" | od -An -tx1 | tr -d ' \n')" != "0061736d" ]]; then
  echo "invalid wasm magic in $out/app_bg.wasm" >&2
  exit 1
fi
echo "workbench web build: $out"
wc -c "$out/app_bg.wasm" "$out/app.js" "$out/index.html"
shasum -a 256 "$out/app_bg.wasm" "$out/app.js" "$out/index.html"
