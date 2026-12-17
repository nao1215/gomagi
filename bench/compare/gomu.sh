#!/usr/bin/env bash
# Measures gomagi against gomu in four situations, on the same packages, the
# same CPUs and the same number of workers, one run at a time:
#
#   full    the first run over the whole module, with no cache
#   common  the same, gomagi making only the kinds of mutant gomu makes too
#   cached  a second run with the cache of the first and nothing changed
#   diff    a run over the changes since the parent of the last commit that
#           changed Go code other than tests, as a pull request
#
# Under the same conditions it measures gremlins and go-mutesting on a first
# run, and gremlins, which keeps its verdicts in --cache-dir from 0.9.0, on
# a second run too; gomagi runs then with its default kinds, the eleven
# gremlins makes. go-mutesting has no cache, so its second run would repeat
# the first.
#
# Run it on an otherwise idle machine with the CPU in its performance
# profile; anything else running skews the times.
#
# Usage: bench/compare/gomu.sh WORKDIR
#
# COMPARE_TARGETS and COMPARE_TOOLS, when set, are extended regular
# expressions that the names of the targets and of the runs must match. A
# cached run selected selects its cache-first run too, which makes the
# cache it reads.
# COMPARE_CPUS names the CPUs every run is pinned to, 0-7 unless set.
# COMPARE_VMEM_KB, 8388608 (8 GiB) unless set, limits the virtual memory of
# every process of a run, so a test process a mutant makes grow fails on
# its own: gomagi stops one at 4 GiB anyway, and gomu has no limit, so a
# runaway test process could make the kernel stop gomu itself.
# COMPARE_MEMORY, such as 15G, runs each run in a systemd scope with that
# memory limit, where the kernel stops only the process that passes it:
# gomu has no memory limit of its own, and one test process a mutant makes
# grow can otherwise take the machine's memory.
# COMPARE_TMP, WORKDIR/tmp unless set, holds the TMPDIR of each run. A
# Unix socket path has at most 107 bytes on Linux, and gomagi adds two
# directories to TMPDIR, so a test that makes a socket there, such as
# TestUnixSocket of gin, needs a short one.
set -euo pipefail

work=$(realpath "${1:?usage: gomu.sh WORKDIR}")
root=$(cd "$(dirname "$0")/../.." && pwd)
workers=4
limit=3600 # seconds per run
cpus=${COMPARE_CPUS:-0-7}
# Absolute, as the runs use it from the directory of a module.
tmproot=$(realpath -m "${COMPARE_TMP:-$work/tmp}")
gocache=$(go env GOCACHE)
empty=4b825dc642cb6eb9a060e54bf8d69288fbee4904 # the empty tree

mkdir -p "$work/tools" "$work/src" "$work/runs"

# gomu at the last commit of its main branch, 19 commits after its last
# release, 0.3.0, with the same kinds of mutant.
GOBIN="$work/tools/gomu-main" go install github.com/sivchari/gomu/cmd/gomu@15c32f98ab6fe873e34471a5e2165d3343106eed
# gremlins and go-mutesting at their latest releases. go-mutesting is the
# jonbaldie fork, which continues avito-tech/go-mutesting.
GOBIN="$work/tools/gremlins" go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.9.2
GOBIN="$work/tools/mutesting" go install github.com/jonbaldie/go-mutesting/v2/cmd/go-mutesting@v2.10.48
(cd "$root" && go build -ldflags "-X github.com/nao1215/gomagi/internal/cli.Version=${GOMAGI_VERSION:-$(git describe --tags --always)}" -o "$work/tools/gomagi/gomagi" ./cmd/gomagi)

# The kinds gomagi makes that gomu also makes, beyond the default ones.
common=remove-calls,zero-returns,remove-blocks,remove-assignments,force-conditions,force-loops,remove-not,invert-booleans,change-numbers,change-strings,remove-statements,nil-errors,replace-arithmetic,replace-comparisons,replace-bitwise

# All eleven kinds of gremlins, five of which it leaves out unless asked.
gremlins_all=(--arithmetic-base --conditionals-boundary --conditionals-negation --increment-decrement --invert-negatives
	--invert-assignments --invert-bitwise --invert-bwassign --invert-logical --invert-loopctrl --remove-self-assignments)

# Measured modules: name, repository, commit.
# The modules of compare.sh.
targets=(
	"cobra https://github.com/spf13/cobra adbc8813901bba65827259daa8e22ff94ec1f30e"
	"pflag https://github.com/spf13/pflag 45c23e5380f6004325d018c001c548012bec00aa"
	"logrus https://github.com/sirupsen/logrus 954b418844d9dd2b6321f3fa09f8aad97e3015de"
	"chi https://github.com/go-chi/chi c64ed7d6635f33a8b2feaff7dcfa55677023ac7d"
	"mux https://github.com/gorilla/mux db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265"
	"toml https://github.com/BurntSushi/toml d733fc535e4a9f3c454e421a87b90ade5d49bf31"
	"uuid https://github.com/google/uuid 2d3c2a9cc518326daf99a383f07c4d3c44317e4d"
	"zap https://github.com/uber-go/zap 4892335e05f14bce8a98a69a577fcf3844a42623"
	"gin https://github.com/gin-gonic/gin eb4d4b52e5a0cf794e915ac2a62f0b0e3c631fa8"
)

clone() { # name url commit
	local dir="$work/src/$1"
	if [ ! -d "$dir/.git" ]; then
		git clone -q "$2" "$dir"
	fi
	git -C "$dir" checkout -q --force "$3"
	git -C "$dir" clean -qfdx
}

# leftovers prints the processes a run left behind: those working in a
# module of $work/src or running a program from the temporary directory of
# a run. gomu stops a go test that hits its limit but not the test binary
# go test started, which then runs on and takes the CPUs of later runs.
# This script and the processes that started it are never among them.
leftovers() {
	local p cwd exe self=" " q=$BASHPID
	while [ "$q" -gt 1 ]; do
		self+="$q "
		q=$(awk '{print $4}' "/proc/$q/stat" 2>/dev/null) || break
	done
	for p in /proc/[0-9]*; do
		[[ $self == *" ${p#/proc/} "* ]] && continue
		cwd=$(readlink "$p/cwd" 2>/dev/null) || continue
		exe=$(readlink "$p/exe" 2>/dev/null) || exe=
		case "$cwd/ $exe" in
		"$work/src/"* | *" $tmproot/"*) echo "${p#/proc/}" ;;
		esac
	done
}

# settle stops what earlier runs left behind and waits, up to ten minutes,
# until the load of the last minute is below 1.5, so every run starts on
# quiet CPUs; it writes what it found to the file $1.
settle() {
	local pids
	pids=$(leftovers)
	if [ -n "$pids" ]; then
		echo "stopped left behind: $(ps -o pid=,etime=,args= -p "${pids//$'\n'/,}" | cut -c1-120 | tr '\n' ';')" >>"$1"
		kill -9 $pids 2>/dev/null || true
		sleep 2
	fi
	local waited=0
	until awk '{exit !($1 < 1.5)}' /proc/loadavg || [ "$waited" -ge 600 ]; do
		sleep 10
		waited=$((waited + 10))
	done
	echo "load at start: $(cut -d' ' -f1-3 /proc/loadavg), waited ${waited}s" >>"$1"
}

selected() { # run
	[ -z "${COMPARE_TOOLS:-}" ] || grep -qE "$COMPARE_TOOLS" <<<"$1"
}

run() { # target run dir keep command...
	local name=$1 tool=$2 dir=$3 keep=$4
	shift 4
	if ! selected "$tool" && ! { [[ $tool == *-cache-first ]] && selected "${tool%-cache-first}-cached"; }; then
		return
	fi
	local out="$work/runs/$name-$tool" tmp="$tmproot/$name-$tool"
	rm -rf "$out" "$tmp"
	mkdir -p "$out" "$tmp"
	settle "$out/settle.txt"
	echo "== $name $tool: $*" >&2
	set +e
	local wrap=()
	if [ -n "${COMPARE_MEMORY:-}" ]; then
		wrap=(systemd-run --user --scope -q -p MemoryMax="$COMPARE_MEMORY" -p OOMPolicy=continue)
	fi
	# time stays outside timeout: timeout stops what it runs at the limit,
	# and a time stopped with it leaves its file empty.
	(ulimit -v "${COMPARE_VMEM_KB:-8388608}" && cd "$dir" && XDG_CACHE_HOME="$work/cache/$name" GOCACHE="$gocache" TMPDIR="$tmp" \
		/usr/bin/time -v -o "$out/time.txt" timeout "$limit" "${wrap[@]}" taskset -c "$cpus" "$@" >"$out/log.txt" 2>&1)
	echo "exit=$?" >"$out/exit.txt"
	set -e
	# What the run left behind stops now, and its temporary files go, as
	# go test killed at its limit leaves its build directory.
	settle "$out/after.txt"
	rm -rf "$tmp"
	# gomu writes its report and its history into the module.
	find "$dir" -maxdepth 1 \( -name 'mutation-report.json' -o -name 'go-mutesting*' \) -exec mv {} "$out/" \;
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
	base=$(git -C "$dir" rev-parse "$(git -C "$dir" log -1 --format=%H -- '*.go' ':!*_test.go')~1")
	# Warm the build cache, so no run pays for the first compilation.
	(cd "$dir" && go test -count=1 ./... >/dev/null)
	g="$work/tools/gomagi/gomagi"

	# gomu goes first: it takes longer, and its times bound the comparison.
	# It walks every directory, where ./... stops at another module: the
	# directories of those modules go into .gomuignore.
	ignore() {
		(cd "$dir" && find . -mindepth 2 -name go.mod -printf '%h/\n' | sed 's|^\./||') >"$dir/.gomuignore"
	}
	for v in main; do
		u="$work/tools/gomu-$v/gomu"
		ignore
		run "$name" "gomu-$v-full" "$dir" - "$u" run --workers "$workers" --incremental=false --output json --fail-on-gate=false .
		# gomu runs the files changed since --base-sha that its history does
		# not hold unchanged. Against the empty tree every file has changed:
		# the first run has no history and runs them all, and the second
		# finds them all unchanged.
		ignore
		run "$name" "gomu-$v-cache-first" "$dir" keep "$u" run --workers "$workers" --base-sha "$empty" --output json --fail-on-gate=false .
		run "$name" "gomu-$v-cached" "$dir" - "$u" run --workers "$workers" --base-sha "$empty" --output json --fail-on-gate=false .
		ignore
		run "$name" "gomu-$v-diff" "$dir" - "$u" run --workers "$workers" --base-sha "$base" --output json --fail-on-gate=false .
	done

	run "$name" gomagi-full "$dir" - "$g" run --workers "$workers" --include-mutators all --output "$work/runs/$name-gomagi-full.json" ./...
	run "$name" gomagi-common "$dir" - "$g" run --workers "$workers" --include-mutators "$common" --output "$work/runs/$name-gomagi-common.json" ./...
	rm -rf "$work/cache/$name"
	run "$name" gomagi-cache-first "$dir" - "$g" run --workers "$workers" --include-mutators all --cache --output "$work/runs/$name-gomagi-cache-first.json" ./...
	run "$name" gomagi-cached "$dir" - "$g" run --workers "$workers" --include-mutators all --cache --output "$work/runs/$name-gomagi-cached.json" ./...
	run "$name" gomagi-diff "$dir" - "$g" run --workers "$workers" --include-mutators all --diff "$base" --output "$work/runs/$name-gomagi-diff.json" ./...

	# gomagi with its default kinds, beside gremlins with the same eleven.
	run "$name" gomagi-default-full "$dir" - "$g" run --workers "$workers" --output "$work/runs/$name-gomagi-default-full.json" ./...
	rm -rf "$work/cache/$name"
	run "$name" gomagi-default-cache-first "$dir" - "$g" run --workers "$workers" --cache --output "$work/runs/$name-gomagi-default-cache-first.json" ./...
	run "$name" gomagi-default-cached "$dir" - "$g" run --workers "$workers" --cache --output "$work/runs/$name-gomagi-default-cached.json" ./...
	gr="$work/tools/gremlins/gremlins"
	run "$name" gremlins-full "$dir" - "$gr" unleash --workers "$workers" "${gremlins_all[@]}" --output "$work/runs/$name-gremlins-full.json" .
	rm -rf "$work/cache/$name-gremlins"
	run "$name" gremlins-cache-first "$dir" - "$gr" unleash --workers "$workers" "${gremlins_all[@]}" --cache-dir "$work/cache/$name-gremlins" --output "$work/runs/$name-gremlins-cache-first.json" .
	run "$name" gremlins-cached "$dir" - "$gr" unleash --workers "$workers" "${gremlins_all[@]}" --cache-dir "$work/cache/$name-gremlins" --output "$work/runs/$name-gremlins-cached.json" .
	# go-mutesting takes the module's packages one by one: given ./..., it
	# refuses a repository that holds other modules, as uber-go/zap does.
	mapfile -t packages < <(cd "$dir" && go list -f '{{.Dir}}' ./... | while read -r d; do r=$(realpath --relative-to=. "$d"); [ "$r" = . ] && echo . || echo "./$r"; done)
	m="$work/tools/mutesting/go-mutesting"
	run "$name" mutesting-full "$dir" - "$m" --workers="$workers" --no-diffs --quiet --logger-summary-json "${packages[@]}"
	# It stops before any mutant when the suite takes longer than its
	# ten-second limit; with a limit from the suite's own time, as the
	# other tools have, it runs.
	if grep -qs "Baseline test failed" "$work/runs/$name-mutesting-full/log.txt"; then
		run "$name" mutesting-timeout-10 "$dir" - "$m" --workers="$workers" --no-diffs --quiet --timeout-coefficient 10 --logger-summary-json "${packages[@]}"
	fi
done
echo "finished" >&2
