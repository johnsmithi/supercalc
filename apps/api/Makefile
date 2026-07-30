# Service-level targets. Container orchestration (dev / prod / down / logs / psql)
# lives in the repository-root Makefile, because it spans web + api + db.

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)

.DEFAULT_GOAL := help
.PHONY: help run-mock run build generate test test-integration lint fmt tidy \
        migrate-create migrate-down

help: ## show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

run-mock: ## MODE 1 — in-memory repositories, no database, no Docker
	APP_MODE=mock go run ./cmd/api

run: ## run on the host against the Dockerised database
	APP_MODE=local go run ./cmd/api

build: ## build the binary locally
	CGO_ENABLED=0 go build -trimpath \
		-ldflags="-s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT)" \
		-o ./bin/api ./cmd/api

generate: ## regenerate sqlc and oapi-codegen output
	go tool sqlc generate
	go tool oapi-codegen -config oapi-codegen.yaml api/openapi.yaml

test: ## unit tests — no Docker, no network
	go test -race -count=1 ./...

test-integration: ## repository tests against a real Postgres via testcontainers
	go test -race -count=1 -tags=integration ./...

lint:
	golangci-lint run

fmt:
	go fmt ./...
	go vet ./...

tidy:
	go mod tidy

## ---- migrations -------------------------------------------------------------
# Created with the migrate image (no local CLI, no build tags), but APPLIED by the
# service at startup — one application path means the schema cannot differ between
# a laptop and production.

migrate-create: ## make migrate-create name=add_orders_index
	@test -n "$(name)" || (echo "usage: make migrate-create name=<snake_case>"; exit 1)
	docker run --rm -v $(PWD)/migrations:/migrations migrate/migrate \
		create -ext sql -dir /migrations -seq $(name)

migrate-down: ## roll back the last migration (local only)
	docker run --rm -v $(PWD)/migrations:/migrations --network host migrate/migrate \
		-path=/migrations -database "$(DATABASE_URL)" down 1
