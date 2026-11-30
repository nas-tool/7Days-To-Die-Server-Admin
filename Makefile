BINARY := 7dtd-admin
VERSION ?= $(shell git describe --tags --exact-match 2>/dev/null || git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: dev dev-api dev-web web web-out build bundle test vet fmt tidy release clean

dev: dev-api

dev-api:
	SEVEN_DAYS_ADMIN_LISTEN=127.0.0.1:7777 SEVEN_DAYS_ADMIN_TRUST_PROXY=true SEVEN_DAYS_ADMIN_BOOTSTRAP_PASSWORD=DevAdmin2026 go run ./cmd/7dtd-admin $(if $(CONFIG),--config $(CONFIG),)

dev-web:
	cd web && pnpm dev

web:
	cd web && pnpm install --frozen-lockfile && pnpm build

web-out:
	@if [ -f web/package.json ]; then $(MAKE) web; fi

build: web-out
	mkdir -p dist
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY) ./cmd/7dtd-admin

bundle: web build

test:
	go test ./...
	cd web && pnpm typecheck

vet:
	go vet ./...

fmt:
	gofmt -l -w .

tidy:
	go mod tidy

release: web-out
	mkdir -p dist
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-amd64 ./cmd/7dtd-admin
	GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-linux-arm64 ./cmd/7dtd-admin
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/$(BINARY)-windows-amd64.exe ./cmd/7dtd-admin

clean:
	rm -rf dist
