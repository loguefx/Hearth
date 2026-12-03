# Hearth build
#   make            build UI + daemon for this machine
#   make dev        run the daemon in dev mode on this PC (TV UI at http://127.0.0.1:7300)
#   make arm64      cross-compile the daemon for Raspberry Pi / ARM64
#   make keygen     create the update signing key (once; keep keys/update.key secret)
#   make release VERSION=0.2.0 BASE=<download url>   build + sign an update (CI does this on tag push)
GO      ?= go
OUT     ?= build
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo 0.1.0-dev)
# Update feed: where devices look for <channel>.json. With GitHub Releases this is
#   https://github.com/OWNER/REPO/releases/latest/download
FEED    ?= https://github.com/loguefx/Hearth/releases/latest/download
PUBKEY  := $(shell cat keys/update.pub 2>/dev/null)
CHANNEL ?= stable
NOTES   ?=
BASE    ?= $(FEED)
LDFLAGS := -s -w -X main.version=$(VERSION) \
           -X hearth/internal/update.PublicKey=$(PUBKEY) \
           -X hearth/internal/update.DefaultFeed=$(FEED)

.PHONY: all ui daemon arm64 amd64 dev clean check keygen release hearth-release

all: daemon

ui/node_modules: ui/package.json
	cd ui && npm install --no-fund --no-audit
	@touch $@

ui: ui/node_modules
	cd ui && npm run build
	rm -rf daemon/internal/web/dist && cp -r ui/dist daemon/internal/web/dist && touch daemon/internal/web/dist/.keep

daemon: ui
	cd daemon && CGO_ENABLED=0 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o ../$(OUT)/hearthd ./cmd/hearthd

amd64: ui
	cd daemon && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o ../$(OUT)/hearthd-amd64 ./cmd/hearthd

arm64: ui
	cd daemon && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -ldflags '$(LDFLAGS)' -o ../$(OUT)/hearthd-arm64 ./cmd/hearthd

hearth-release:
	cd daemon && $(GO) build -o ../$(OUT)/hearth-release ./cmd/hearth-release

keygen: hearth-release
	./$(OUT)/hearth-release keygen -out keys

release: amd64 arm64 hearth-release
	@test -n "$(PUBKEY)" || (echo "no keys/update.pub: run 'make keygen' first" && exit 1)
	@test -n "$(BASE)" || (echo "set BASE (or FEED) to where the binaries will be downloadable" && exit 1)
	./$(OUT)/hearth-release sign -version $(VERSION) -channel $(CHANNEL) -base $(BASE) -notes "$(NOTES)" \
		linux/amd64=$(OUT)/hearthd-amd64 linux/arm64=$(OUT)/hearthd-arm64 > $(OUT)/$(CHANNEL).json
	@echo "Upload $(OUT)/hearthd-amd64, $(OUT)/hearthd-arm64 and $(OUT)/$(CHANNEL).json to $(BASE)"

dev: daemon
	./$(OUT)/hearthd -dev

check:
	cd daemon && $(GO) vet ./... && $(GO) test ./...
	cd ui && npx svelte-check --tsconfig ./tsconfig.json

clean:
	rm -rf $(OUT) ui/dist
