#!/bin/sh
# Builds engine.wasm and THIRD_PARTY_LICENSES in a container. Needs Docker.
set -eu
cd "$(dirname "$0")"
docker run --rm -v "$PWD:/engine:ro" rust:1.100.1-slim@sha256:bdf548b9314415469f081d13981d641e7720fb716ca288af2006993cdf8fd819 sh -euc '
  exec 3>&1 >&2
  rustup target add wasm32-unknown-unknown
  cp -r /engine /build && cd /build
  RUSTFLAGS="-C target-feature=+simd128,+bulk-memory" cargo build --release --locked --target wasm32-unknown-unknown
  cp target/wasm32-unknown-unknown/release/engine.wasm .
  {
    echo "engine.wasm contains these Rust crates."
    cargo tree --locked --target wasm32-unknown-unknown -e normal,no-proc-macro --prefix none -f "{p}|{l}" | sed "s/ (\*)//" | sort -u | grep -v "^engine " |
    while IFS="|" read -r crate licence; do
      case $crate in
        "resvg "*) dir=resvg crate="resvg v0.51.0, changed: see engine/resvg/CHANGES.md" ;;
        *) dir=$(ls -d /usr/local/cargo/registry/src/*/"$(echo "$crate" | sed "s/ (proc-macro)//; s/ v/-/")") ;;
      esac
      echo; echo "==== $crate: $licence"
      find "$dir" -maxdepth 1 -iname "licen[sc]e*" -o -maxdepth 1 -iname "copying*" | sort | while read -r f; do echo "---- ${f##*/}"; cat "$f"; echo; done
    done
  } > THIRD_PARTY_LICENSES
  tar cf - engine.wasm THIRD_PARTY_LICENSES >&3
' | tar xf - -C ..
