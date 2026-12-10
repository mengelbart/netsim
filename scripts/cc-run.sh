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
cd "$root"
go mod edit -replace "github.com/quic-go/quic-go=$src" -print > "$src.mod"
# CCA_DIR: local module dir for github.com/mengelbart/cca, the fork's own replace is ignored
if [ -n "${CCA_DIR:-}" ]; then
	go mod edit -modfile="$src.mod" -require "github.com/mengelbart/cca@v0.0.0-00010101000000-000000000000" -replace "github.com/mengelbart/cca=$CCA_DIR"
fi
cp go.sum "$src.sum"
rm -rf "$dst"
mkdir -p "$dst"
NETSIM_CC=$ccs NETSIM_OUT=$dst go test -count=1 -tags quicfork -modfile="$src.mod" ./simulation -run "$run"
python3 -I scripts/analyze.py "$dst"
