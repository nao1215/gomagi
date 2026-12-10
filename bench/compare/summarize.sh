#!/usr/bin/env bash
# Writes the speed table of bench/compare/speed.md from the runs of
# compare.sh.
#
# Usage: bench/compare/summarize.sh WORKDIR > bench/compare/speed.md
#
# Every count comes from the tool's own report: the status of each mutant in
# the gremlins-layout JSON of gomagi and gremlins, and the summary JSON of
# go-mutesting. The score is computed the same way for every tool, killed /
# (killed + lived), go-mutesting's escaped mutants counting as lived.
set -euo pipefail

work=$(realpath "${1:?usage: summarize.sh WORKDIR}")
limit=3600 # the seconds compare.sh gives a run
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

counts() { # tool report -> mutants killed lived timedout notcovered
	case "$1" in
	mutesting-*)
		jq -r '"\(.totalMutantsCount) \(.killedCount) \(.escapedCount) 0 \(.notCoveredCount)"' "$2"
		;;
	gomagi*)
		jq -r '[.files[].mutants[].status] as $s
			| [($s | length),
			   ($s | map(select(. == "Killed")) | length),
			   ($s | map(select(. == "Survived")) | length),
			   ($s | map(select(. == "Timeout")) | length),
			   ($s | map(select(. == "NoCoverage")) | length)] | map(tostring) | join(" ")' "$2"
		;;
	*)
		jq -r '[.files[].mutations[].status] as $s
			| [($s | length),
			   ($s | map(select(. == "KILLED")) | length),
			   ($s | map(select(. == "LIVED")) | length),
			   ($s | map(select(. == "TIMED OUT")) | length),
			   ($s | map(select(. == "NOT COVERED")) | length)] | map(tostring) | join(" ")' "$2"
		;;
	esac
}

# The gomagi that compare.sh built, as its --version prints it.
gomagi_version=$("$work/tools/gomagi/gomagi" --version | awk '{print $2}')

label() {
	case "$1" in
	gomagi) echo "gomagi $gomagi_version" ;;
	gomagi-covering-only) echo "gomagi $gomagi_version \`--covering-only\`" ;;
	gremlins) echo "gremlins 0.8.0" ;;
	gremlins-timeout-10) echo "gremlins 0.8.0 with --timeout-coefficient 10" ;;
	gremlins-test-selection) echo "gremlins 0.8.0 with --test-selection" ;;
	mutesting-v2) echo "go-mutesting 2.10.46" ;;
	mutesting-v2-per-test) echo "go-mutesting 2.10.46 with --per-test" ;;
	mutesting-v2-timeout-10) echo "go-mutesting 2.10.46 with --timeout-coefficient 10" ;;
	esac
}

# The measured targets, in the order compare.sh lists them.
targets=$(grep -oE '^\s*"[a-z0-9-]+ https' "$(dirname "$0")/compare.sh" | tr -d '\t "' | sed 's/https$//')

cpu=$(awk -F': ' '/^model name/ {print $2; exit}' /proc/cpuinfo)
# The first paragraph describes the method; docgen leaves it out of the
# README.
echo "Measured on $(date -r "$runs" +%Y-%m-%d) with [bench/compare/compare.sh](https://github.com/nao1215/gomagi/blob/main/bench/compare/compare.sh): $cpu, $(nproc) threads, $(GOTOOLCHAIN=local go env GOVERSION), power profile $(powerprofilesctl get 2>/dev/null || echo unknown), four workers per tool, one run at a time."
echo

# speedup FAMILY: the range of a tool family's wall time over gomagi's, across
# the targets, such as "2.5x to 16x".
speedup() {
	for target in $targets; do
		[ -f "$runs/$target-gomagi/time.txt" ] || continue
		base=$(wall "$runs/$target-gomagi/time.txt")
		for dir in "$runs/$target-$1" "$runs/$target-$1-"*; do
			# A run that stopped before any mutant has no report to count.
			[ -f "$dir/go-mutesting-summary.json" ] || [ -f "$dir.json" ] || continue
			[ -f "$dir/time.txt" ] && awk -v a="$(wall "$dir/time.txt")" -v b="$base" 'BEGIN { print a / b }'
		done
	done | sort -g | awk 'function x(r) { return r < 10 ? sprintf("%.1fx", r) : sprintf("%dx", r + 0.5) }
		NR == 1 { lo = $1 } { hi = $1 } END { printf "%s to %s", x(lo), x(hi) }'
}
echo "On these packages gomagi was $(speedup gremlins) faster than gremlins and $(speedup mutesting) faster than go-mutesting, each in its fastest configuration measured."
echo

for target in $targets; do
	[ -f "$runs/$target-gomagi.json" ] || continue
	# The target's line in compare.sh: name, repository, commit, package.
	read -r _ repo commit dir _ <<<"$(grep -o "\"$target https[^\"]*\"" "$(dirname "$0")/compare.sh" | tr -d '"')"
	sub=${dir#.}
	sub=${sub#/}
	sub=${sub%...}
	sub=${sub%/}
	package=${repo#https://}${sub:+/$sub}
	[ "${dir%...}" != "$dir" ] && package=$package/...
	echo "[$package]($repo/tree/$commit${sub:+/$sub}) at ${commit:0:7}"
	echo
	echo "| Tool | Wall time | Mutants | Per mutant | Killed | Lived | Timed out | Not covered | Score | Left running |"
	echo "|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|"
	for tool in gomagi gomagi-covering-only gremlins gremlins-timeout-10 gremlins-test-selection mutesting-v2 mutesting-v2-timeout-10 mutesting-v2-per-test; do
		dir="$runs/$target-$tool"
		[ -f "$dir/time.txt" ] || continue
		case "$tool" in
		mutesting-*) report="$dir/go-mutesting-summary.json" ;;
		*) report="$runs/$target-$tool.json" ;;
		esac
		if [ "$(cat "$dir/exit.txt")" = "exit=124" ]; then
			echo "| $(label "$tool") | >$((limit / 3600))h | stopped at the limit | | | | | | | |"
			continue
		fi
		if [ ! -f "$report" ]; then
			echo "| $(label "$tool") | $(duration "$(wall "$dir/time.txt")") | no report ($(cat "$dir/exit.txt")) | | | | | | | |"
			continue
		fi
		read -r mutants killed lived timedout notcovered <<<"$(counts "$tool" "$report")"
		seconds=$(wall "$dir/time.txt")
		per=$(awk -v s="$seconds" -v n="$mutants" 'BEGIN { if (n > 0) printf "%.0f ms", s * 1000 / n }')
		score=$(awk -v k="$killed" -v l="$lived" 'BEGIN { if (k + l > 0) printf "%.1f%%", 100 * k / (k + l) }')
		echo "| $(label "$tool") | $(duration "$seconds") | $mutants | $per | $killed | $lived | $timedout | $notcovered | $score | $(cat "$dir/left.txt") |"
	done
	echo
done
