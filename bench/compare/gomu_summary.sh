#!/usr/bin/env bash
# Writes the tables of bench/compare/gomu.md from the runs of gomu.sh: for
# each module and situation, the wall time and the mutants of each tool.
#
# Usage: bench/compare/gomu_summary.sh WORKDIR > bench/compare/gomu.md
#
# Every count comes from the tool's own report: the status of each mutant in
# the JSON of gomagi, and the statistics of gomu's mutation-report.json. A
# run that failed or hit the time limit shows its exit code.
set -euo pipefail

work=$(realpath "${1:?usage: gomu_summary.sh WORKDIR}")
runs="$work/runs"

wall() { # time.txt -> seconds
	awk -F': ' '/Elapsed \(wall clock\)/ {
		n = split($2, p, ":"); s = 0
		for (i = 1; i <= n; i++) s = s * 60 + p[i]
		printf "%.1f", s
	}' "$1"
}

duration() { # seconds -> 1m02s
	awk -v s="$1" 'BEGIN {
		m = int(s / 60); r = s - m * 60
		if (m == 0) printf "%.1fs", r; else printf "%dm%02ds", m, int(r + 0.5)
	}'
}

mutants() { # target run -> mutants killed
	local name=$1 run=$2
	case "$run" in
	gomagi*)
		jq -r '[.files[].mutants[].status] as $s | "\($s | length) \($s | map(select(. == "Killed" or . == "Timeout")) | length)"' "$runs/$name-$run.json"
		;;
	gomu*)
		local report="$runs/$name-$run/mutation-report.json"
		if [ -f "$report" ]; then
			jq -r '"\(.totalMutants) \(.statistics.killed + .statistics.timedOut)"' "$report"
		else
			echo "0 0"
		fi
		;;
	esac
}

cell() { # target run -> "time (N mutants)"
	local name=$1 run=$2 dir="$runs/$1-$2"
	if [ ! -f "$dir/time.txt" ]; then
		echo "not run"
		return
	fi
	local code
	code=$(sed 's/exit=//' "$dir/exit.txt")
	local t
	t=$(duration "$(wall "$dir/time.txt")")
	read -r total killed < <(mutants "$name" "$run")
	if [ "$code" != 0 ]; then
		echo "$t, exit $code"
		return
	fi
	echo "$t ($total mutants, $killed killed)"
}

ratio() { # target slower faster -> 12x
	local a b
	a=$(wall "$runs/$1-$2/time.txt")
	b=$(wall "$runs/$1-$3/time.txt")
	awk -v a="$a" -v b="$b" 'BEGIN { r = a / b; if (r >= 10) printf "%.0fx", r; else printf "%.1fx", r }'
}

for name in $(find "$runs" -maxdepth 1 -name '*-gomagi-full' -printf '%f\n' | sed 's/-gomagi-full$//' | sort); do
	echo
	echo "### $name"
	echo
	echo "| Situation | gomagi | gomu main | gomagi is faster by |"
	echo "|---|---|---|---|"
	for s in "first run over the module:full:full" "only the kinds both tools make:common:full" "second run, nothing changed:cached:cached" "the last commit as a pull request:diff:diff"; do
		IFS=: read -r label g u <<<"$s"
		echo "| $label | $(cell "$name" "gomagi-$g") | $(cell "$name" "gomu-main-$u") | $(ratio "$name" "gomu-main-$u" "gomagi-$g") |"
	done
done
