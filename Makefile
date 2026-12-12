# Hookline developer tasks. Requires GNU make, Go 1.26+, pnpm; Docker for `up`.
SHELL := /bin/bash
COMPOSE := docker compose -f deploy/compose/docker-compose.yml
DATABASE_URL ?= postgres://hookline:hookline@localhost:5432/hookline?sslmode=disable
TEST_DATABASE_URL ?= postgres://hookline:hookline@localhost:5432/hookline_test?sslmode=disable
GOOSE := go run github.com/pressly/goose/v3/cmd/goose@v3.30.2
SQLC := go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1

.PHONY: up down logs migrate sqlc build test test-integration test-web lint vet vuln cover loadtest seed keys web e2e

up: ## start PostgreSQL, Redis, all binaries, the console and observability
	$(COMPOSE) up -d --build

down:
	$(COMPOSE) down

logs:
	$(COMPOSE) logs -f --tail=100

migrate:
	$(GOOSE) -dir db/migrations postgres "$(DATABASE_URL)" up

sqlc:
	cd db && $(SQLC) generate

build:
	CGO_ENABLED=0 go build -trimpath -o bin/ ./cmd/...

test: ## unit tests (no external services)
	go test -race -count=1 ./...

test-integration: ## needs PostgreSQL (TEST_DATABASE_URL) or Docker for testcontainers
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race -count=1 -tags=integration -p 1 ./...

cover:
	TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -tags=integration -p 1 -coverprofile=coverage.out \
	  ./internal/delivery/... ./internal/ratelimit/... ./internal/breaker/... ./internal/signing/... ./internal/ssrf/... ./internal/messages/...
	go tool cover -func=coverage.out | tail -1

vet:
	go vet ./...

lint: vet
	golangci-lint run ./...

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@latest ./...

web:
	cd apps/web && pnpm install && pnpm build

test-web:
	cd apps/web && pnpm lint && pnpm typecheck && pnpm test

e2e:
	cd apps/web && pnpm exec playwright test

loadtest:
	k6 run loadtest/k6/ingest.js

seed: ## demo data for local use only (clearly labelled)
	go run ./cmd/api seed

keys: ## print fresh random keys for .env
	@echo "JWT_SIGNING_KEY=$$(openssl rand -base64 32)"
	@echo "MASTER_ENCRYPTION_KEY=$$(openssl rand -base64 32)"
