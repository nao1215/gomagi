#!/usr/bin/env bash
# Measures gomagi against other Go mutation testing tools on the same
# packages, with the same number of workers, one run at a time. Run it on an
# otherwise idle machine; anything else running skews the times.
#
# Usage: bench/compare/compare.sh WORKDIR
#
# COMPARE_TARGETS and COMPARE_TOOLS, when set, are extended regular
# expressions that the names of the targets and of the runs must match, to
# measure some of them again, such as COMPARE_TOOLS='^gomagi'.
# GOMAGI_VERSION, when set, labels the gomagi rows, as a release whose
# code the working tree holds; git describe labels them otherwise.
#
# WORKDIR receives clones of the measured modules at fixed commits, the tools
# at fixed versions, and one directory per run with its log, report and
# /usr/bin/time output. The modules are cloned, never used in place, because
# go-mutesting writes each mutant into the source file it mutates.
set -euo pipefail

work=$(realpath "${1:?usage: compare.sh WORKDIR}")
root=$(cd "$(dirname "$0")/../.." && pwd)
workers=4
limit=3600 # seconds per run; a run that takes longer is reported as such

mkdir -p "$work/tools" "$work/src" "$work/runs"

# Tools at fixed versions. go-mutesting is the jonbaldie fork, which
# continues avito-tech/go-mutesting.
GOBIN="$work/tools/gremlins" go install github.com/go-gremlins/gremlins/cmd/gremlins@v0.8.0
GOBIN="$work/tools/mutesting-v2" go install github.com/jonbaldie/go-mutesting/v2/cmd/go-mutesting@v2.10.46
(cd "$root" && go build -ldflags "-X github.com/nao1215/gomagi/internal/cli.Version=${GOMAGI_VERSION:-$(git describe --tags --always)}" -o "$work/tools/gomagi/gomagi" ./cmd/gomagi)

# Measured modules: name, repository, commit, package pattern, extra
# environment. Each run covers the whole module, as gremlins does with the
# module's directory whatever path it is given.
targets=(
	"cobra https://github.com/spf13/cobra adbc8813901bba65827259daa8e22ff94ec1f30e ./... -"
	"pflag https://github.com/spf13/pflag 45c23e5380f6004325d018c001c548012bec00aa ./... -"
	"logrus https://github.com/sirupsen/logrus 954b418844d9dd2b6321f3fa09f8aad97e3015de ./... -"
	"chi https://github.com/go-chi/chi c64ed7d6635f33a8b2feaff7dcfa55677023ac7d ./... -"
	"mux https://github.com/gorilla/mux db9d1d0073d27a0a2d9a8c1bc52aa0af4374d265 ./... -"
	"toml https://github.com/BurntSushi/toml d733fc535e4a9f3c454e421a87b90ade5d49bf31 ./... -"
	"uuid https://github.com/google/uuid 2d3c2a9cc518326daf99a383f07c4d3c44317e4d ./... -"
	"zap https://github.com/uber-go/zap 4892335e05f14bce8a98a69a577fcf3844a42623 ./... -"
	"gin https://github.com/gin-gonic/gin eb4d4b52e5a0cf794e915ac2a62f0b0e3c631fa8 ./... -"
)

gremlins_all=(--arithmetic-base --conditionals-boundary --conditionals-negation --increment-decrement --invert-negatives
	--invert-assignments --invert-bitwise --invert-bwassign --invert-logical --invert-loopctrl --remove-self-assignments)

clone() { # name url commit
	local dir="$work/src/$1"
	if [ ! -d "$dir/.git" ]; then
		git clone -q "$2" "$dir"
	fi
	git -C "$dir" checkout -q --force "$3"
	git -C "$dir" clean -qfdx
}

run() { # target tool dir env command...
	local name=$1 tool=$2 dir=$3 env=$4
	shift 4
	if [ -n "${COMPARE_TOOLS:-}" ] && ! grep -qE "$COMPARE_TOOLS" <<<"$tool"; then
		return
	fi
	local out="$work/runs/$name-$tool"
	rm -rf "$out"
	mkdir -p "$out"
	echo "== $name $tool: $*" >&2
	# Every process of the run inherits COMPARE_RUN, so the processes it
	# leaves behind, such as a test binary a mutant keeps looping after its
	# tool gave up, can be found and counted once the tool exits.
	local marker="COMPARE_RUN=$name-$tool-$$"
	local envs=("$marker")
	[ "$env" != "-" ] && envs+=("$env")
	set +e
	(cd "$dir" && env "${envs[@]}" timeout "$limit" /usr/bin/time -v -o "$out/time.txt" "$@" >"$out/log.txt" 2>&1)
	echo "exit=$?" >"$out/exit.txt"
	set -e
	sleep 1
	local left=0 p
	for p in /proc/[0-9]*; do
		if tr '\0' '\n' <"$p/environ" 2>/dev/null | grep -qx "$marker"; then
			kill -9 "${p#/proc/}" 2>/dev/null && left=$((left + 1))
		fi
	done
	echo "$left" >"$out/left.txt"
	# go-mutesting writes its reports into the working directory.
	find "$dir" -maxdepth 1 -name 'go-mutesting*' -exec mv {} "$out/" \;
	git -C "$dir" checkout -q --force HEAD
	git -C "$dir" clean -qfdx
}

for t in "${targets[@]}"; do
	read -r name url commit pattern env <<<"$t"
	if [ -n "${COMPARE_TARGETS:-}" ] && ! grep -qE "$COMPARE_TARGETS" <<<"$name"; then
		continue
	fi
	clone "$name" "$url" "$commit"
	dir="$work/src/$name"
	envs=()
	[ "$env" != "-" ] && envs=("$env")
	# Warm the build cache, so no tool pays for the first compilation.
	(cd "$dir" && env "${envs[@]}" go test -count=1 "$pattern" >/dev/null)
	run "$name" gomagi "$dir" "$env" "$work/tools/gomagi/gomagi" run --workers "$workers" --output "$work/runs/$name-gomagi.json" "$pattern"
	run "$name" gomagi-covering-only "$dir" "$env" "$work/tools/gomagi/gomagi" run --workers "$workers" --covering-only --output "$work/runs/$name-gomagi-covering-only.json" "$pattern"
	run "$name" gremlins "$dir" "$env" "$work/tools/gremlins/gremlins" unleash --workers "$workers" "${gremlins_all[@]}" --output "$work/runs/$name-gremlins.json" .
	# gremlins counts compilation inside its time limit, so its default limit
	# times out most mutants of a package with fast tests; ten is the factor
	# gomagi uses.
	run "$name" gremlins-timeout-10 "$dir" "$env" "$work/tools/gremlins/gremlins" unleash --workers "$workers" "${gremlins_all[@]}" --timeout-coefficient 10 --output "$work/runs/$name-gremlins-timeout-10.json" .
	# --test-selection runs only the tests that execute the mutated line, as
	# gomagi does; --map-workers builds that map with as many processes as
	# the run has workers.
	run "$name" gremlins-test-selection "$dir" "$env" "$work/tools/gremlins/gremlins" unleash --workers "$workers" "${gremlins_all[@]}" --test-selection --map-workers "$workers" --output "$work/runs/$name-gremlins-test-selection.json" .
	# go-mutesting takes the module's packages one by one: given ./..., it
	# refuses a repository that holds other modules, as uber-go/zap does.
	mapfile -t packages < <(cd "$dir" && env "${envs[@]}" go list -f '{{.Dir}}' "$pattern" | while read -r d; do r=$(realpath --relative-to=. "$d"); [ "$r" = . ] && echo . || echo "./$r"; done)
	run "$name" mutesting-v2 "$dir" "$env" "$work/tools/mutesting-v2/go-mutesting" --workers="$workers" --no-diffs --quiet --logger-summary-json "${packages[@]}"
	# go-mutesting stops before any mutant when the suite takes longer than
	# its ten-second limit; with a limit from the suite's own time, as the
	# other tools have, it runs.
	if grep -qs "Baseline test failed" "$work/runs/$name-mutesting-v2/log.txt"; then
		run "$name" mutesting-v2-timeout-10 "$dir" "$env" "$work/tools/mutesting-v2/go-mutesting" --workers="$workers" --no-diffs --quiet --timeout-coefficient 10 --logger-summary-json "${packages[@]}"
	fi
	run "$name" mutesting-v2-per-test "$dir" "$env" "$work/tools/mutesting-v2/go-mutesting" --workers="$workers" --no-diffs --quiet --coverage --per-test --logger-summary-json "${packages[@]}"
done
echo "finished" >&2
