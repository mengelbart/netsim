#!/usr/bin/env bash
# Run the media simulations against a commit of the quic-go fork.
# Usage: scripts/cc-run.sh <commit> <cc>[,<cc>...] [go test -run pattern]
# Results go to out/<cc list>-<commit>/, the fork's working tree is not touched.
set -euo pipefail

fork=${QUIC_GO_FORK:-$HOME/src/github.com/mengelbart/quic-go}
commit=$(git -C "$fork" rev-parse --short "$1")
ccs=$2
run=${3:-TestRoQ}
root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
src=$root/out/quic-go-$commit
dst=$root/out/${ccs//,/+}-$commit

if [ ! -d "$src" ]; then
	mkdir -p "$src"
	git -C "$fork" archive "$commit" | tar -x -C "$src"
fi
cd "$root/simulation"
go mod edit -replace "github.com/quic-go/quic-go=$src" -print > "$src.mod"
cca_version=$(go mod edit -json "$src/go.mod" | python3 -I -c 'import json, sys; print(next((r["Version"] for r in json.load(sys.stdin).get("Require") or [] if r["Path"] == "github.com/mengelbart/cca"), ""))')
if [ -n "$cca_version" ]; then
	go mod edit -modfile="$src.mod" -require "github.com/mengelbart/cca@$cca_version"
fi
# CCA_DIR: local module dir that replaces github.com/mengelbart/cca
if [ -n "${CCA_DIR:-}" ]; then
	go mod edit -modfile="$src.mod" -require "github.com/mengelbart/cca@${cca_version:-v0.0.0-00010101000000-000000000000}" -replace "github.com/mengelbart/cca=$CCA_DIR"
fi
cat go.sum "$src/go.sum" | sort -u > "$src.sum"
rm -rf "$dst"
mkdir -p "$dst"
NETSIM_CC=$ccs NETSIM_OUT=$dst go test -count=1 -tags quicfork -modfile="$src.mod" . -run "$run"
python3 -I "$root/scripts/analyze.py" "$dst"
