#!/usr/bin/env bash
# Run the pion WebRTC media simulations n times and aggregate the results.
# Usage: scripts/pion-runs.sh <cc> <feedback> <interval> <label> [n] [go test -run pattern]
#   cc        gcc or copa (cca controller), or bwe for pion/bwe GCC
#   feedback  twcc or ccfb
#   interval  receiver feedback interval such as 20ms, "" for pion's default
# CCA_COMMIT selects the cca commit for all cca modules, default is simulation/go.mod's.
# NETSIM_RATE_SMOOTHING defaults to match-roq for cca/pion. Set it to a
# numeric weight to override the match or to "" for the cca/pion default.
# Run i uses encoder seed i.
# Results go to out/<label>-run<i>/ and out/<label>-run<i>.txt.
set -euo pipefail

cc=$1
feedback=$2
interval=$3
label=$4
n=${5:-3}
pattern=${6:-.}
smoothing=${NETSIM_RATE_SMOOTHING-match-roq}
root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
cd "$root"

mod=()
if [ -n "${CCA_COMMIT:-}" ] && [ "$cc" != bwe ]; then
	ver=$(go mod download -json "github.com/mengelbart/cca@$CCA_COMMIT" | python3 -I -c 'import json, sys; print(json.load(sys.stdin)["Version"])')
	tmp=$root/out/pion-$label-$ver
	cp simulation/go.mod "$tmp.mod"
	cp simulation/go.sum "$tmp.sum"
	for m in cca cca/pion; do
		go mod edit -modfile="$tmp.mod" -require "github.com/mengelbart/$m@$ver"
	done
	go mod edit -modfile="$tmp.mod" -replace "github.com/mengelbart/cca/pion/rtcpfb=github.com/mengelbart/cca/pion/rtcpfb@$ver"
	(cd simulation && GOFLAGS=-mod=mod go mod tidy -modfile="$tmp.mod" >/dev/null 2>&1) || true
	mod=(-modfile="$tmp.mod")
fi

if [ "$cc" = bwe ]; then
	test=TestWebRTC
	[ "$feedback" = ccfb ] && test=TestWebRTCCCFB
else
	test=TestWebRTCCCA
fi
for i in $(seq 1 "$n"); do
	dst=$root/out/$label-run$i
	rm -rf "$dst"
	mkdir -p "$dst"
	(cd simulation && NETSIM_CCA=$([ "$cc" = bwe ] || echo "$cc") NETSIM_FEEDBACK=$feedback NETSIM_FB_INTERVAL=$interval NETSIM_RATE_SMOOTHING=$smoothing NETSIM_SEED=$i NETSIM_OUT=$dst \
		go test -count=1 "${mod[@]}" . -run "^$test\$/$pattern") > "$dst.log" 2>&1 || { tail -20 "$dst.log"; exit 1; }
	python3 -I scripts/analyze.py "$dst" > "out/$label-run$i.txt"
done
runs=()
for i in $(seq 1 "$n"); do runs+=("out/$label-run$i.txt"); done
python3 -I scripts/aggregate.py "${runs[@]}"
