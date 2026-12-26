GO ?= go
GOLANGCI_LINT ?= golangci-lint
ARCH_LINT ?= go-arch-lint
ATAGO ?= atago
# The base the complexity check compares with.
BASE ?= origin/main

.PHONY: build test coverage lint arch tidy complexity harai e2e thirdparty mutation demo website docs docs-check clean help
.DEFAULT_GOAL := help

build: ## Build the gomagi command into the repository root
	$(GO) build -trimpath -o gomagi ./cmd/gomagi

test: ## Run the unit tests in a random order
	$(GO) test -shuffle=on ./...

# Unit tests and the atago specs both count: the specs run a gomagi built
# with -cover, so a line only the command line reaches is still measured.
coverage: ## Write cover.out from the unit tests and the E2E specs combined
	@set -eu; \
	work=$$(mktemp -d); trap 'rm -rf "$$work"' EXIT; \
	mkdir -p "$$work/unit" "$$work/e2e" "$$work/bin"; \
	$(GO) test -cover -covermode=atomic -coverpkg=./... ./... -args -test.gocoverdir="$$work/unit"; \
	$(GO) build -cover -covermode=atomic -coverpkg=./... -o "$$work/bin/gomagi" ./cmd/gomagi; \
	GOCACHE="$$($(GO) env GOCACHE)" GOMAGI="$$work/bin/gomagi" GOCOVERDIR="$$work/e2e" env -u GITHUB_ACTIONS $(ATAGO) run --ci e2e/atago; \
	$(GO) tool covdata textfmt -i="$$work/unit,$$work/e2e" -o=cover.out; \
	$(GO) tool cover -func=cover.out | tail -n 1

lint: tidy arch complexity harai docs-check ## Run every linter
	$(GOLANGCI_LINT) run ./...
	# Files built only on Windows, such as the job objects of gotool.
	GOOS=windows $(GOLANGCI_LINT) run ./...
	$(GOLANGCI_LINT) fmt --diff

tidy: ## Check that go.mod and go.sum match the imports
	$(GO) mod tidy -diff

arch: ## Check the package dependency rules in .go-arch-lint.yml
	$(ARCH_LINT) check

complexity: ## Check function complexity and length
	$(GOLANGCI_LINT) run -c .golangci-complexity.yml ./...

harai: ## Check for unreachable functions, duplicated statements and misnamed test files
	$(GO) tool harai

# A scenario that moves HOME would move the module cache with it. A go
# command that then fetches its toolchain leaves it read-only in the
# scenario's directory, which atago cannot remove.
e2e: build ## Run the atago specs against the gomagi command
	GOCACHE="$$($(GO) env GOCACHE)" GOMODCACHE="$$($(GO) env GOMODCACHE)" GOMAGI="$(CURDIR)/gomagi" env -u GITHUB_ACTIONS $(ATAGO) run --ci e2e/atago

thirdparty: build ## Run gomagi on the pinned third-party modules (clones them; tens of minutes)
	GOCACHE="$$($(GO) env GOCACHE)" GOMODCACHE="$$($(GO) env GOMODCACHE)" GOMAGI="$(CURDIR)/gomagi" env -u GITHUB_ACTIONS $(ATAGO) run --ci --parallel 1 e2e/thirdparty

docs: ## Regenerate the parts of README.md and website/content that restate the code
	$(GO) run ./cmd/internal/docgen

docs-check: ## Fail when README.md or website/content drift from the code
	$(GO) run ./cmd/internal/docgen --check

website: ## Build the documentation site into website/public
	cd website && hugo --gc --minify --cleanDestinationDir

demo: build ## Record doc/images/demo.gif with vhs
	vhs doc/vhs/demo.tape

mutation: build ## Run gomagi on its own packages
	./gomagi run --verify 20 ./...

clean: ## Remove build products
	rm -f gomagi cover.out cover.html

help: ## Show the targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "}; {printf "%-12s %s\n", $$1, $$2}'
