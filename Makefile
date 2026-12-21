VERSION := $(shell git describe --tags --always 2>/dev/null || echo dev)
BUILD_TIME_UTC := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
GIT_COMMIT := $(shell git rev-parse --short=12 HEAD 2>/dev/null || echo unknown)
LDFLAGS := -s -w \
	-X main.version=$(VERSION) \
	-X main.gitCommit=$(GIT_COMMIT) \
	-X main.buildTimeUTC=$(BUILD_TIME_UTC)
GOEXE := $(shell go env GOEXE)
# One pin for the Makefile and the CI lint job; see .github/workflows/ci.yml.
GOLANGCI_VERSION := $(shell cat .golangci-version)
RUNE_SOURCE ?= /tmp/rune-ref
WEB_UI ?= $(if $(DEEPZORA_WEB_UI),$(DEEPZORA_WEB_UI),react)

.PHONY: build web-ui web-ui-verify workbench-web workbench-web-build workbench-web-stage workbench-web-verify workbench-web-service-verify workbench-web-no-node-verify workbench-rust-test verify-wp01-s5-s7 verify-wp02-probe verify-wp10-organizer verify-wp10-rust-organizer verify-wp10-rust-organizer-window verify-wp11-workbench-host verify-wp11-browser-pane verify-wp11-browser-host verify-wp14-workbench-organizer verify-wp14-workbench-official-plugin verify-wp12-migration verify-engine-sdk-external verify-wp07-acp-host verify-wp09-modules verify-wp08-plugincenter verify-cross-build vet fmt lint lint-go lint-install lint-cross lint-update testdup test desktop-test desktop-test-short desktop-test-times hooks cross clean

build:
	node scripts/prepare-web-ui.mjs --mode $(WEB_UI)
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/deepzora$(GOEXE) ./cmd/deepzora
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/deepzora-plugin-example$(GOEXE) ./cmd/deepzora-plugin-example

# WP-14 shared Rune workbench web bundle; requires a Rune source checkout with
# scripts/web-build.sh and Python 3.11+ (override RUNE_SOURCE/RUNE_WEB_PYTHON).
workbench-web: workbench-web-build workbench-web-verify

workbench-web-build:
	RUNE_SOURCE=$(RUNE_SOURCE) ./scripts/build-workbench-web.sh

workbench-web-stage: workbench-web-build
	node scripts/prepare-web-ui.mjs --mode shared-wasm

workbench-web-verify:
	python3 scripts/verify-wp14-workbench-web.py

workbench-web-service-verify:
	python3 scripts/verify-wp14-workbench-service.py

workbench-web-no-node-verify:
	python3 scripts/verify-wp15-no-node-runtime.py

workbench-rust-test:
	cd desktop-rust && CARGO_NET_OFFLINE=true cargo test --workspace --offline

verify-wp01-s5-s7:
	python3 scripts/refactor-baseline-s5-s7.py

verify-wp02-probe:
	cd desktop-rust && CARGO_NET_OFFLINE=true cargo test --offline -p deepzora-ui-probe

verify-wp10-organizer:
	python3 scripts/verify-wp10-organizer.py

verify-wp10-rust-organizer:
	python3 scripts/verify-wp10-rust-organizer.py

verify-wp10-rust-organizer-window:
	python3 scripts/verify-wp10-rust-organizer-window.py

verify-wp11-workbench-host:
	python3 scripts/verify-wp11-workbench-host.py

verify-wp11-browser-pane:
	python3 scripts/verify-wp11-browser-pane.py

verify-wp11-browser-host:
	python3 scripts/verify-wp11-browser-host.py

verify-wp14-workbench-organizer:
	python3 scripts/verify-wp14-workbench-organizer.py

verify-wp14-workbench-official-plugin:
	python3 scripts/verify-wp14-workbench-official-plugin.py

verify-wp12-migration:
	python3 scripts/verify-wp12-migration.py

verify-engine-sdk-external:
	python3 scripts/verify-engine-sdk-external.py

verify-wp07-acp-host:
	go build -o bin/deepzora-engine ./cmd/deepzora-engine
	python3 docs/plans/deepzora-refactor/wp-07/host_example/acp_host.py --binary bin/deepzora-engine --evidence docs/plans/deepzora-refactor/wp-07/evidence/acp-host

verify-wp09-modules:
	python3 scripts/verify-wp09-modules.py

verify-wp08-plugincenter:
	go test ./internal/plugincenter -count=1
	go test ./internal/cli -run TestPluginOfficialCLI -count=1
	go test ./internal/pluginpkg -count=1

verify-cross-build:
	python3 scripts/verify-cross-build.py

web-ui:
	node scripts/prepare-web-ui.mjs --mode $(WEB_UI)

web-ui-verify:
	node scripts/prepare-web-ui.mjs verify

vet:
	go vet ./...

fmt:
	gofmt -w .

# Both gates CI runs, at the version CI pins. Skipping golangci-lint locally
# trades a second here for a ten-minute CI round trip: `modernize` findings in
# particular never surface in `go vet`.
lint: lint-go
	go run ./tools/repolint

lint-go:
	@command -v golangci-lint >/dev/null || { echo "golangci-lint not installed; run: make lint-install"; exit 1; }
	@have=$$(golangci-lint version --short 2>/dev/null); want=$$(echo "$(GOLANGCI_VERSION)" | sed 's/^v//'); \
		[ "$$have" = "$$want" ] || echo "warning: local golangci-lint $$have, CI pins $$want (make lint-install)"
	golangci-lint run --timeout=5m ./...

# CGO_ENABLED=0 keeps the install working where a stray clang on PATH shadows
# the toolchain and breaks runtime/cgo.
lint-install:
	CGO_ENABLED=0 go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_VERSION)

lint-update:
	go run ./tools/repolint -update

# Flags test bodies duplicated across files and tests that only re-exercise a
# shared helper through a one-line forwarding wrapper. CI runs the same command
# with -strict in the lint job.
testdup:
	go run ./tools/testdup -strict

# Linting one GOOS leaves every //go:build windows and darwin file unchecked.
lint-cross:
	@for t in "linux ." "darwin ." "windows ." "linux desktop" "windows desktop"; do \
		set -- $$t; \
		echo "== golangci-lint GOOS=$$1 ($$2)"; \
		(cd $$2 && GOOS=$$1 golangci-lint run --timeout=5m ./...) || exit 1; \
	done

test:
	go test ./...

# The desktop suite needs ~25m locally, past go's default 10m test alarm
# (the TaggedHistory migrations alone are ~389s), so these targets pin a wider one.
desktop-test:
	cd desktop && go test -timeout=25m .

desktop-test-short:
	cd desktop && go test -short -timeout=25m .

desktop-test-times:
	cd desktop && go test -count=1 -timeout=25m -json . | python3 ../scripts/desktop-test-times.py

hooks:
	@git config core.hooksPath .githooks
	@echo "installed: core.hooksPath -> .githooks (pre-push runs go vet)"

cross:
	@mkdir -p dist
	node scripts/prepare-web-ui.mjs --mode $(WEB_UI)
	@for p in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "build $$os/$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS)" -o dist/deepzora-$$os-$$arch$$ext ./cmd/deepzora; \
	done

clean:
	rm -rf bin dist
