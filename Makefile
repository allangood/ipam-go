COMPOSE ?= docker compose
export PATH := $(HOME)/.local/go/bin:$(PATH)

.PHONY: test test-go test-web web build dev-up dev-down run-dev

test: test-go test-web

test-go:
	go test ./internal/...

test-web:
	cd web && npm test -- --run

web:
	cd web && npm ci && npm run build

build: web
	CGO_ENABLED=0 go build -trimpath -o bin/ipam ./cmd/ipam

dev-up:
	mkdir -p dev/run/kea dev/run/data
	[ -f dev/run/kea/kea-dhcp4.conf ] || cp dev/kea/* dev/run/kea/
	$(COMPOSE) -f docker-compose.dev.yml up -d
	./dev/adguard-init.sh
	./dev/seed.sh

dev-down:
	$(COMPOSE) -f docker-compose.dev.yml down

run-dev:
	set -a && . ./dev/ipam.env && set +a && go run ./cmd/ipam
