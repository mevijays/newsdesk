#!/bin/sh
# Local CI: everything that must pass before a package is marked done.
set -e
cd "$(dirname "$0")/.."
unformatted=$(gofmt -l cmd internal web/embed.go)
[ -z "$unformatted" ] || { echo "gofmt needed: $unformatted"; exit 1; }
go vet ./...
GOOS=windows go vet ./...
go test -race ./...
(cd web && npm run typecheck && npm test && npm run build)
make build-all
