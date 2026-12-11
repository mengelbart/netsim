#!/usr/bin/env bash
# Run scripts/cc-run.sh n times for one fork commit and aggregate the results.
# Usage: scripts/cc-runs.sh <commit> <cc> <label> [n] [go test -run pattern]
# Results go to out/<label>-run<i>/ and out/<label>-run<i>.txt, the qlogs of
# the first run to out/<label>-qlog/.
set -euo pipefail

commit=$1
cc=$2
label=$3
n=${4:-3}
run=${5:-TestRoQ}
root=$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)
short=$(git -C "${QUIC_GO_FORK:-$HOME/src/github.com/mengelbart/quic-go}" rev-parse --short "$commit")
cd "$root"
for i in $(seq 1 "$n"); do
	if [ "$i" = 1 ]; then
		rm -rf "out/$label-qlog"
		mkdir -p "out/$label-qlog"
		export QLOGDIR=$root/out/$label-qlog
	else
		unset QLOGDIR
	fi
	scripts/cc-run.sh "$commit" "$cc" "$run" > "out/$label-run$i.txt" 2>&1
	rm -rf "out/$label-run$i"
	cp -r "out/${cc//,/+}-$short" "out/$label-run$i"
done
runs=()
for i in $(seq 1 "$n"); do runs+=("out/$label-run$i.txt"); done
python3 -I scripts/aggregate.py "${runs[@]}"
python3 -I scripts/qlog_modes.py "out/$label-qlog"
