VERSION ?= 0.1.0-dev
LDFLAGS := -s -w -X newsdesk/internal/core.Version=$(VERSION)
TARGETS := darwin/arm64 darwin/amd64 windows/amd64 windows/arm64

.PHONY: web build e2e-build e2e build-all companion test check wp-up wp-seed wp-down dev-web

web:
	cd web && npm ci && npm run build

# The web pages are embedded, so they are built first; without that the binary keeps old pages.
build:
	cd web && npm run build
	CGO_ENABLED=0 go build -ldflags "$(LDFLAGS)" -o bin/newsdesk ./cmd/newsdesk

# For browser tests only: the master key is a plain file in the data folder, so
# the real keychain is never touched. Never ship this binary.
e2e-build:
	cd web && npm run build
	CGO_ENABLED=0 go build -tags e2etest -ldflags "$(LDFLAGS)" -o bin/newsdesk-e2e ./cmd/newsdesk

# Browser tests of the whole app against the Docker WordPress sites (docs/E2E.md).
e2e: e2e-build
	cd web && npm run e2e

build-all:
	cd web && npm run build
	@for t in $(TARGETS); do \
	  os=$${t%/*}; arch=$${t#*/}; ext=; extra=; \
	  if [ $$os = windows ]; then ext=.exe; extra="-H windowsgui"; fi; \
	  CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -ldflags "$(LDFLAGS) $$extra" -o bin/newsdesk-$$os-$$arch$$ext ./cmd/newsdesk || exit 1; \
	  echo "built $$t"; \
	done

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
