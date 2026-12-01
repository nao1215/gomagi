#!/usr/bin/env bash
# Measures how often gomagi's parallel verdicts differ from serial ones. A
# run with one worker cannot collide with itself, so its verdicts are the
# reference; it runs twice, and the mutants the two serial runs disagree on
# are noise from tests whose outcome varies, not gomagi's error. Runs one
# module at a time; run it on an otherwise idle machine.
#
# Usage: bench/accuracy/accuracy.sh WORKDIR [NAME...]
#
# WORKDIR receives clones of the modules at fixed commits and one report per
# run. bench/accuracy/confusion.py WORKDIR prints the comparison.
set -euo pipefail

work=$(realpath "${1:?usage: accuracy.sh WORKDIR [NAME...]}")
shift
root=$(cd "$(dirname "$0")/../.." && pwd)
workers=4

mkdir -p "$work/src" "$work/runs"
(cd "$root" && go build -trimpath -o "$work/gomagi" ./cmd/gomagi)

# Modules: name, url, commit, package pattern. chi's middleware has a test
# that listens on a fixed port; gjson's tests are mostly time-boxed random
# tests; uuid and semver are quick.
targets=(
	"chi https://github.com/go-chi/chi c64ed7d6635f33a8b2feaff7dcfa55677023ac7d ./middleware"
	"gjson https://github.com/tidwall/gjson eac321fcfa0d566563f1bd173c91fffbc6c48ec2 ."
	"uuid https://github.com/google/uuid 2d3c2a9cc518326daf99a383f07c4d3c44317e4d ."
	"semver https://github.com/Masterminds/semver dd2b995c61c39ddd668b23ac919b04d607be35ab ."
)

selected=" $* "
wanted() { # name
	[ "$selected" = "  " ] || [[ "$selected" == *" $1 "* ]]
}

for t in "${targets[@]}"; do
	read -r name url commit pattern <<<"$t"
	wanted "$name" || continue
	dir="$work/src/$name"
	if [ ! -d "$dir/.git" ]; then
		git clone -q "$url" "$dir"
	fi
	git -C "$dir" checkout -q "$commit"
	for run in serial-1:1 serial-2:1 parallel-1:$workers parallel-2:$workers; do
		label=${run%%:*}
		n=${run##*:}
		out="$work/runs/$name/$label"
		[ -f "$out/report.json" ] && continue
		mkdir -p "$out/tmp"
		echo "$name $label" >&2
		(cd "$dir" && TMPDIR="$out/tmp" /usr/bin/time -o "$out/time" -f "%e s, %M KB" \
			"$work/gomagi" run --workers "$n" --output "$out/report.json" "$pattern" >"$out/stdout" 2>"$out/stderr") || true
		git -C "$dir" status --porcelain >"$out/litter"
	done
done
