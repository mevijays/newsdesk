VERSION ?= 0.1.0-dev
LDFLAGS := -s -w -X newsdesk/internal/core.Version=$(VERSION)
# Where the update notice looks for new releases (release builds only).
UPDATE_REPO ?= mevijays/newsdesk
GOBUILD := CGO_ENABLED=0 go build -trimpath
TARGETS := darwin/arm64 darwin/amd64 windows/amd64 windows/arm64

.PHONY: web build e2e-build e2e build-all release companion test check wp-up wp-seed wp-down dev-web

web:
	cd web && npm ci && npm run build

# The web pages are embedded, so they are built first; without that the binary keeps old pages.
build:
	cd web && npm run build
	$(GOBUILD) -ldflags "$(LDFLAGS)" -o bin/newsdesk ./cmd/newsdesk

# For browser tests only: the master key is a plain file in the data folder, so
# the real keychain is never touched. Never ship this binary.
e2e-build:
	cd web && npm run build
	$(GOBUILD) -tags e2etest -ldflags "$(LDFLAGS)" -o bin/newsdesk-e2e ./cmd/newsdesk

# Browser tests of the whole app against the Docker WordPress sites (docs/E2E.md).
e2e: e2e-build
	cd web && npm run e2e

build-all:
	cd web && npm run build
	@for t in $(TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; ext=; extra=; \
	  if [ $$os = windows ]; then ext=.exe; extra="-H windowsgui"; fi; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS) $$extra" -o bin/newsdesk-$$os-$$arch$$ext ./cmd/newsdesk || exit 1; \
	  echo "built $$t"; \
	done

# Everything for one release in dist/VERSION: the Mac disk image, the Windows
# installer and portable programs, the WordPress plugin and checksums.
# Example: make release VERSION=1.0.0 or VERSION=1.0.0-beta   (signing: docs/RELEASING.md)
RELEASE_LDFLAGS := $(LDFLAGS) -X newsdesk/internal/core.UpdateRepo=$(UPDATE_REPO)
release:
	@echo "$(VERSION)" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$$' || { echo "VERSION must be like 1.2.3 or 1.2.3-beta, not $(VERSION)"; exit 1; }
	@git diff --quiet HEAD || { echo "commit your changes first: a release is built from a commit"; exit 1; }
	rm -rf dist/$(VERSION) && mkdir -p dist/$(VERSION) bin/release
	cd web && npm ci && npm run build
	GOOS=darwin GOARCH=arm64 $(GOBUILD) -ldflags "$(RELEASE_LDFLAGS)" -o bin/release/newsdesk-darwin-arm64 ./cmd/newsdesk
	GOOS=darwin GOARCH=amd64 $(GOBUILD) -ldflags "$(RELEASE_LDFLAGS)" -o bin/release/newsdesk-darwin-amd64 ./cmd/newsdesk
	scripts/package-mac.sh $(VERSION) bin/release/newsdesk-darwin-arm64 bin/release/newsdesk-darwin-amd64 dist/$(VERSION)
	scripts/package-windows.sh $(VERSION) "$(RELEASE_LDFLAGS)" dist/$(VERSION)
	cd companion && zip -qrX ../dist/$(VERSION)/newsdesk-companion-$(VERSION).zip newsdesk-companion
	cd dist/$(VERSION) && shasum -a 256 * > SHA256SUMS.txt
	@ls -l dist/$(VERSION)

# The WordPress plugin as an upload for Plugins > Add New; the app serves the same files at /api/companion.zip.
companion:
	mkdir -p bin
	rm -f bin/newsdesk-companion.zip
	cd companion && zip -qrX ../bin/newsdesk-companion.zip newsdesk-companion

test:
	go test ./...

check:
	./scripts/check.sh

wp-up:
	docker compose -f test/e2e/compose.yml up -d
wp-seed:
	./test/e2e/seed.sh
wp-down:
	docker compose -f test/e2e/compose.yml down
dev-web:
	cd web && npm run dev
