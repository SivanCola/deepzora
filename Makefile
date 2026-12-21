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

.PHONY: build web-ui web-ui-verify workbench-web workbench-web-build workbench-web-stage workbench-web-verify workbench-web-service-verify workbench-web-no-node-verify workbench-rust-test verify-wp01-s5-s7 verify-wp02-probe verify-wp10-organizer verify-wp10-rust-organizer verify-wp10-rust-organizer-window verify-wp11-workbench-host verify-wp11-browser-pane verify-wp14-workbench-organizer verify-wp14-workbench-official-plugin verify-wp12-migration verify-engine-sdk-external verify-wp07-acp-host verify-wp09-modules verify-wp08-plugincenter verify-cross-build vet fmt lint lint-go lint-install lint-cross lint-update testdup test desktop-test desktop-test-short desktop-test-times hooks cross clean

build:
	node scripts/prepare-web-ui.mjs --mode $(WEB_UI)
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/deepzora$(GOEXE) ./cmd/deepzora
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/deepzora-plugin-example$(GOEXE) ./cmd/deepzora-plugin-example
