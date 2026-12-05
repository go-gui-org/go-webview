.PHONY: test test-race vet vet-cross lint lint-bin build prepush

# Repo-local bin for the pinned linter. The version lives in
# tools/lint/go.mod: `make lint` and CI build the same binary from it.
LINT_DIR = $(CURDIR)/.bin
LINT_BIN = $(LINT_DIR)/golangci-lint

# Resolve modules from go.mod, as CI does, not from a local go.work that
# points at a ../go-gui working copy.
GO := GOWORK=off go
LINT := GOWORK=off $(LINT_BIN)

# Platforms vetted from any host. The helper only runs on the desktop ones;
# on the others Open returns ErrUnsupported, and that path must compile.
CROSS = darwin/arm64 linux/amd64 linux/arm64 windows/amd64 android/arm64 js/wasm

test:
	$(GO) test ./...

test-race:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

vet-cross:
	@for t in $(CROSS); do \
	  echo "vet $$t"; \
	  CGO_ENABLED=0 GOOS=$${t%/*} GOARCH=$${t#*/} $(GO) vet ./... || exit 1; \
	done

# GOOS/GOARCH/CGO_ENABLED are cleared so a caller that sets them for a lint
# target does not cross-compile the linter itself.
$(LINT_BIN): tools/lint/go.mod tools/lint/go.sum
	GOWORK=off GOOS= GOARCH= CGO_ENABLED=0 GOFLAGS= GOBIN=$(LINT_DIR) \
	  go -C tools/lint install \
	  github.com/golangci/golangci-lint/v2/cmd/golangci-lint

lint-bin: $(LINT_BIN)

lint: $(LINT_BIN)
	$(LINT) run ./...

build:
	$(GO) build ./...

# Full local check before a push: what CI runs, from one host.
prepush: test-race vet vet-cross lint build
