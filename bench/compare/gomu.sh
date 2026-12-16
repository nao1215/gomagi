#!/usr/bin/env bash
# Measures gomagi against gomu in four situations, on the same packages, the
# same CPUs and the same number of workers, one run at a time:
#
#   full    the first run over the whole module, with no cache
#   common  the same, gomagi making only the kinds of mutant gomu makes too
#   cached  a second run with the cache of the first and nothing changed
#   diff    a run over the last commit of the module, as a pull request
#
# Run it on an otherwise idle machine with the CPU in its performance
# profile; anything else running skews the times.
#
# Usage: bench/compare/gomu.sh WORKDIR
#
# COMPARE_TARGETS and COMPARE_TOOLS, when set, are extended regular
# expressions that the names of the targets and of the runs must match.
# COMPARE_CPUS names the CPUs every run is pinned to, 0-7 unless set.
set -euo pipefail

work=$(realpath "${1:?usage: gomu.sh WORKDIR}")
root=$(cd "$(dirname "$0")/../.." && pwd)
workers=4
limit=3600 # seconds per run
cpus=${COMPARE_CPUS:-0-7}
gocache=$(go env GOCACHE)
empty=4b825dc642cb6eb9a060e54bf8d69288fbee4904 # the empty tree

mkdir -p "$work/tools" "$work/src" "$work/runs"

# gomu at its last release and at the last commit of its main branch.
GOBIN="$work/tools/gomu-v0.3.0" go install github.com/sivchari/gomu/cmd/gomu@v0.3.0
GOBIN="$work/tools/gomu-main" go install github.com/sivchari/gomu/cmd/gomu@15c32f9af3cd0fc1ad7aa1c6e7b98df0e0a5b55b
(cd "$root" && go build -ldflags "-X github.com/nao1215/gomagi/internal/cli.Version=${GOMAGI_VERSION:-$(git describe --tags --always)}" -o "$work/tools/gomagi/gomagi" ./cmd/gomagi)

# The kinds gomagi makes that gomu also makes, beyond the default ones.
common=remove-calls,zero-returns,remove-blocks,remove-assignments,force-conditions,force-loops,remove-not,invert-booleans,change-numbers,change-strings,remove-statements,nil-errors,replace-arithmetic,replace-comparisons,replace-bitwise

# Measured modules: name, repository, commit. The commit's parent is the
# base of the diff runs.
targets=(
	"uuid https://github.com/google/uuid 2d3c2a9cc518326daf99a383f07c4d3c44317e4d"
	"mux https://github.com/gorilla/mux db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265"
	"pflag https://github.com/spf13/pflag 45c23e5380f6004325d018c001c548012bec00aa"
)

clone() { # name url commit
	local dir="$work/src/$1"
	if [ ! -d "$dir/.git" ]; then
		git clone -q "$2" "$dir"
	fi
	git -C "$dir" checkout -q --force "$3"
	git -C "$dir" clean -qfdx
}

run() { # target run dir keep command...
	local name=$1 tool=$2 dir=$3 keep=$4
	shift 4
	if [ -n "${COMPARE_TOOLS:-}" ] && ! grep -qE "$COMPARE_TOOLS" <<<"$tool"; then
		return
	fi
	local out="$work/runs/$name-$tool"
	rm -rf "$out"
	mkdir -p "$out"
	echo "== $name $tool: $*" >&2
	set +e
	(cd "$dir" && XDG_CACHE_HOME="$work/cache/$name" GOCACHE="$gocache" timeout "$limit" \
		/usr/bin/time -v -o "$out/time.txt" taskset -c "$cpus" "$@" >"$out/log.txt" 2>&1)
	echo "exit=$?" >"$out/exit.txt"
	set -e
	# gomu writes its report and its history into the module.
	find "$dir" -maxdepth 1 -name 'mutation-report.json' -exec mv {} "$out/" \;
	if [ "$keep" = keep ]; then
		find "$dir" -maxdepth 1 -name '.gomu_history.json' -exec cp {} "$out/" \;
	else
		git -C "$dir" clean -qfdx
	fi
	git -C "$dir" checkout -q --force HEAD
}

for t in "${targets[@]}"; do
	read -r name url commit <<<"$t"
	if [ -n "${COMPARE_TARGETS:-}" ] && ! grep -qE "$COMPARE_TARGETS" <<<"$name"; then
		continue
	fi
	clone "$name" "$url" "$commit"
	dir="$work/src/$name"
	base=$(git -C "$dir" rev-parse HEAD~1)
	# Warm the build cache, so no run pays for the first compilation.
	(cd "$dir" && go test -count=1 ./... >/dev/null)
	g="$work/tools/gomagi/gomagi"

	run "$name" gomagi-full "$dir" - "$g" run --workers "$workers" --include-mutators all --output "$work/runs/$name-gomagi-full.json" ./...
	run "$name" gomagi-common "$dir" - "$g" run --workers "$workers" --include-mutators "$common" --output "$work/runs/$name-gomagi-common.json" ./...
	rm -rf "$work/cache/$name"
	run "$name" gomagi-cache-first "$dir" - "$g" run --workers "$workers" --include-mutators all --cache --output "$work/runs/$name-gomagi-cache-first.json" ./...
	run "$name" gomagi-cached "$dir" - "$g" run --workers "$workers" --include-mutators all --cache --output "$work/runs/$name-gomagi-cached.json" ./...
	run "$name" gomagi-diff "$dir" - "$g" run --workers "$workers" --include-mutators all --diff "$base" --output "$work/runs/$name-gomagi-diff.json" ./...

	for v in main v0.3.0; do
		u="$work/tools/gomu-$v/gomu"
		run "$name" "gomu-$v-full" "$dir" - "$u" run --workers "$workers" --incremental=false --output json --fail-on-gate=false .
		# gomu runs the files changed since --base-sha that its history does
		# not hold unchanged. Against the empty tree every file has changed:
		# the first run has no history and runs them all, and the second
		# finds them all unchanged.
		run "$name" "gomu-$v-cache-first" "$dir" keep "$u" run --workers "$workers" --base-sha "$empty" --output json --fail-on-gate=false .
		run "$name" "gomu-$v-cached" "$dir" - "$u" run --workers "$workers" --base-sha "$empty" --output json --fail-on-gate=false .
		run "$name" "gomu-$v-diff" "$dir" - "$u" run --workers "$workers" --base-sha "$base" --output json --fail-on-gate=false .
	done
done
echo "finished" >&2
