#!/usr/bin/env bash
# Writes the tables of bench/compare/gomu.md from the runs of gomu.sh: for
# each module and situation, the wall time and the mutants of each tool.
#
# Usage: bench/compare/gomu_summary.sh WORKDIR > bench/compare/gomu.md
#
# Every count comes from the tool's own report: the status of each mutant in
# the JSON of gomagi and of gremlins, the statistics of gomu's
# mutation-report.json and the summary JSON of go-mutesting. A
# run that hit the 60-minute limit shows so, and one that failed its exit
# code; the speed-up compares only runs that both ended.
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
	gremlins*)
		jq -r '[.files[].mutations[].status] as $s | "\($s | length) \($s | map(select(. == "KILLED" or . == "TIMED OUT" or . == "RUN TIMED OUT")) | length)"' "$runs/$name-$run.json"
		;;
	mutesting*)
		jq -r '"\(.totalMutantsCount) \(.killedCount)"' "$runs/$name-$run/go-mutesting-summary.json"
		;;
	gomu*)
		local report="$runs/$name-$run/mutation-report.json"
		# gomu writes no report when nothing changed since its history.
		if [ -f "$report" ]; then
			jq -r '"\(.totalMutants) \(.statistics.killed + .statistics.timedOut)"' "$report"
		else
			echo "- -"
		fi
		;;
	esac
}

cell() { # target run -> "time (N mutants)"
	local name=$1 run=$2 dir="$runs/$1-$2"
	if [ ! -d "$dir" ]; then
		echo "not run"
		return
	fi
	# A run still going and one stopped before it wrote its exit status,
	# by a signal or a full disk, look the same here.
	local code=""
	[ -f "$dir/exit.txt" ] && code=$(sed 's/exit=//' "$dir/exit.txt")
	if [ -z "$code" ]; then
		echo "running or stopped"
		return
	fi
	# timeout ended the run at its limit, the 60 minutes of gomu.sh.
	if [ "$code" = 124 ]; then
		echo "over 60m (stopped)"
		return
	fi
	local t
	t=$(duration "$(wall "$dir/time.txt")")
	if [ "$code" != 0 ]; then
		echo "$t, exit $code"
		return
	fi
	read -r total killed < <(mutants "$name" "$run")
	if [ "$total" = - ]; then
		echo "$t (no report)"
		return
	fi
	echo "$t ($total mutants, $killed killed)"
}

ratio() { # target slower faster -> 12x, or - unless both ran to the end
	local d a b
	for d in "$runs/$1-$2" "$runs/$1-$3"; do
		if [ ! -f "$d/time.txt" ] || [ "$(cat "$d/exit.txt" 2>/dev/null)" != exit=0 ]; then
			echo -
			return
		fi
	done
	a=$(wall "$runs/$1-$2/time.txt")
	b=$(wall "$runs/$1-$3/time.txt")
	awk -v a="$a" -v b="$b" 'BEGIN { if (a <= 0 || b <= 0) { print "-"; exit } r = a / b; if (r >= 10) printf "%.0fx", r; else printf "%.1fx", r }'
}

# Every module with a run of any tool, whichever runs COMPARE_TOOLS chose.
for name in $(find "$runs" -mindepth 1 -maxdepth 1 -type d -printf '%f\n' | sed -E 's/-(gomagi|gomu-main|gremlins|mutesting)-[a-z0-9-]+$//' | sort -u); do
	echo
	echo "### $name"
	echo
	echo "| Situation | gomagi | gomu main | gomagi is faster by |"
	echo "|---|---|---|---|"
	for s in "first run over the module:full:full" "only the kinds both tools make:common:full" "second run, nothing changed:cached:cached" "the last commit as a pull request:diff:diff"; do
		IFS=: read -r label g u <<<"$s"
		echo "| $label | $(cell "$name" "gomagi-$g") | $(cell "$name" "gomu-main-$u") | $(ratio "$name" "gomu-main-$u" "gomagi-$g") |"
	done
	# go-mutesting stops before any mutant when the suite outlasts its
	# ten-second limit; gomu.sh then runs it with a limit ten times the
	# suite's time.
	m=mutesting-full
	[ -d "$runs/$name-mutesting-timeout-10" ] && m=mutesting-timeout-10
	echo
	echo "| Situation | gomagi, default kinds | gremlins 0.9.2 | go-mutesting 2.10.48 | gomagi is faster by |"
	echo "|---|---|---|---|---|"
	echo "| first run over the module | $(cell "$name" gomagi-default-full) | $(cell "$name" gremlins-full) | $(cell "$name" "$m") | $(ratio "$name" gremlins-full gomagi-default-full) / $(ratio "$name" "$m" gomagi-default-full) |"
	echo "| second run, nothing changed | $(cell "$name" gomagi-default-cached) | $(cell "$name" gremlins-cached) | no cache | $(ratio "$name" gremlins-cached gomagi-default-cached) / - |"
done
