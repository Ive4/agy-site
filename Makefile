VERSION ?= 1.0.0
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || echo unknown)
LDFLAGS := -s -w -X github.com/devsite/devsite/internal/version.Version=$(VERSION) -X github.com/devsite/devsite/internal/version.Commit=$(COMMIT) -X github.com/devsite/devsite/internal/version.Date=$(DATE)

ifeq ($(OS),Windows_NT)
BIN_EXT := .exe
else
BIN_EXT :=
endif

.PHONY: all build web vet test plugin-validate package-linux clean

all: build

web:
	node web/build.mjs
	npm --prefix web/mcp-app run build

build:
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/devsite$(BIN_EXT) ./cmd/devsite
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o plugins/devsite/bin/devsite$(BIN_EXT) ./cmd/devsite

package-linux:
	pwsh -File scripts/package-linux.ps1 -Version $(VERSION)

vet:
	CGO_ENABLED=0 go vet ./...

test:
	CGO_ENABLED=0 go test -count=1 -v ./...

plugin-validate: build
	agy plugin validate plugins/devsite --strict --json

clean:
	rm -rf bin/ dist/ plugins/devsite/bin/devsite plugins/devsite/bin/devsite.exe
