# Vesper. Run `make help` for the commands. `make check` is the one to remember: it is everything CI
# requires, and it is what a pull request has to survive.

GO          ?= go
PNPM        ?= pnpm
WEB_DIR     := web
VERSION_PKG := github.com/AutumnsGrove/vesper/internal/version
VERSION     ?= r$(shell git rev-list --count HEAD 2>/dev/null || echo 0).$(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
LDFLAGS     := -s -w -X $(VERSION_PKG).Version=$(VERSION)
GOFUMPT     ?= $(shell command -v gofumpt 2>/dev/null || echo "$(GO) run mvdan.cc/gofumpt@v0.12.0")

.DEFAULT_GOAL := help
.PHONY: help check check-fast fmt fmt-check vet lint test nocgo scripts watcher-test backup-test ingest-corpus web web-check build run docker clean voicebox-install voicebox-test

help: ## List the commands
	@grep -E '^[a-zA-Z0-9_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*## "}{printf "  %-12s %s\n", $$1, $$2}'

check: fmt-check vet lint test nocgo scripts watcher-test backup-test web-check ## Everything CI requires, locally
	@echo "check: all green"

check-fast: fmt-check vet test ## The pre-commit subset: no lint, no frontend build, no scripts
	@echo "check-fast: green"

fmt: ## Format Go
	$(GOFUMPT) -l -w .

fmt-check: ## Fail if a Go file is not gofumpt-clean
	@out="$$($(GOFUMPT) -l .)"; \
	if [ -n "$$out" ]; then echo "not gofumpt-clean (run make fmt):"; echo "$$out"; exit 1; fi
	@echo "fmt-check: clean"

vet: ## go vet
	$(GO) vet ./...

lint: ## staticcheck and golangci-lint (both must be installed; see docs/BUILD.md)
	staticcheck ./...
	golangci-lint run

test: ## The Go tests under the race detector. -race needs cgo; the shipped binary never does
	CGO_ENABLED=1 $(GO) test -race -count=1 ./...

nocgo: ## The invariant: our code and every dependency build with cgo off
	CGO_ENABLED=0 $(GO) build ./...
	@if $(GO) list -deps -f '{{if .CgoFiles}}{{.ImportPath}}{{end}}' ./... | grep -v '^$$'; then \
		echo "a dependency needs cgo; Vesper is pure Go (AGENTS.md)"; exit 1; fi
	@echo "nocgo: clean"

scripts: ## Tests for the repository's own scripts
	node --test scripts/*.test.mjs

watcher-test: ## The update watcher's paths, against fake docker, curl and timeout commands
	bash deploy/watcher/test.sh

backup-test: ## The nightly backup's paths, against fake docker and rclone commands
	bash deploy/backup/test.sh

# The live epub corpus: Autumn's own library, not in the repository. Skips quietly when it is not there, so CI
# is unaffected. Point CORPUS at another folder to read that instead.
CORPUS ?= $(HOME)/Library/Mobile Documents/com~apple~CloudDocs/Books

ingest-corpus: ## Read the live epub corpus and check every chapter slices (needs the books on disk)
	@if [ ! -d "$(CORPUS)" ]; then echo "ingest-corpus: no books at $(CORPUS); set CORPUS=... to run it"; exit 0; fi
	VESPER_EPUB_CORPUS="$(CORPUS)" $(GO) test ./internal/ingest -run TestCorpus -count=1 -v

web: ## Build the frontend into web/build
	cd $(WEB_DIR) && $(PNPM) install --frozen-lockfile
	cd $(WEB_DIR) && $(PNPM) run build

web-check: ## Frontend types, lint, formatting, build, and the no-outside-addresses guard
	cd $(WEB_DIR) && $(PNPM) install --frozen-lockfile
	cd $(WEB_DIR) && $(PNPM) run check
	cd $(WEB_DIR) && $(PNPM) run test
	cd $(WEB_DIR) && $(PNPM) run lint
	cd $(WEB_DIR) && $(PNPM) run format:check
	cd $(WEB_DIR) && $(PNPM) run build
	node scripts/check-no-external.mjs $(WEB_DIR)/build

build: web ## The binary with the frontend embedded, into bin/vesper
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/vesper ./cmd/vesper

run: ## Run on the loopback address from source
	$(GO) run ./cmd/vesper

voicebox-install: ## macOS only: install or update the voice box as a login service
	voicebox/deploy/install.sh

voicebox-test: ## The voice box's own tests (pure logic; VESPER_VOICEBOX_SLOW=1 for the model)
	cd voicebox && .venv/bin/python -m pytest -q

docker: ## Build the image for this machine, tagged vesper:local (the box pulls CI's, it never builds)
	docker build --build-arg VERSION=$(VERSION) -t vesper:local .

clean: ## Remove build output, keeping the embed placeholder
	rm -rf bin $(WEB_DIR)/.svelte-kit $(WEB_DIR)/build
	mkdir -p $(WEB_DIR)/build && touch $(WEB_DIR)/build/.gitkeep
