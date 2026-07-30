COMPOSE := docker compose --env-file .env.docker
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)

.DEFAULT_GOAL := help
.PHONY: help mock-web mock-api dev prod prod-scale db down down-v \
        logs-web logs-api logs-edge logs-otel obs psql test lint

help: ## show this help
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

## ---- MODE 1 — mocks, no Docker ----------------------------------------------

mock-web: ## frontend with MSW, no backend
	cd apps/web && npm run dev:mock

mock-api: ## Go service with in-memory repositories, no database
	cd apps/api && $(MAKE) run-mock

## ---- MODE 2 — local, real Postgres ------------------------------------------

dev: ## web + api + db, HMR and live reload
	$(COMPOSE) up --build

## ---- MODE 3 — production artifacts ------------------------------------------

prod: ## built images behind the nginx edge, exactly what ships
	VERSION=$(VERSION) COMMIT=$(COMMIT) \
		$(COMPOSE) -f docker-compose.prod.yml up --build

prod-scale: ## make prod-scale n=3 — rescale API replicas and re-resolve at the edge
	@test -n "$(n)" || (echo "usage: make prod-scale n=<replicas>"; exit 1)
	$(COMPOSE) -f docker-compose.prod.yml up -d --scale api=$(n) --no-recreate api
	# nginx resolved the api hostname at startup, so it must restart to see
	# the new replicas.
	$(COMPOSE) -f docker-compose.prod.yml restart edge
	$(COMPOSE) -f docker-compose.prod.yml ps

## ---- helpers ----------------------------------------------------------------

db: ## start Postgres only — then run an app on the host (cd apps/api && make run)
	$(COMPOSE) up -d db

down: ## stop containers, keep the database volume
	$(COMPOSE) down

down-v: ## stop containers and DROP the database volume
	$(COMPOSE) down -v

logs-web:
	$(COMPOSE) logs -f web

logs-api:
	$(COMPOSE) logs -f api

logs-edge: ## edge access/error log (mode 3)
	$(COMPOSE) -f docker-compose.prod.yml logs -f edge

logs-otel: ## collector log — first place to look when telemetry is missing
	$(COMPOSE) logs -f otel-collector

obs: ## open Grafana (dashboards are provisioned from infra/observability)
	@echo "Grafana    http://localhost:3000"
	@echo "Prometheus http://localhost:9090"
	@echo "Tempo      http://localhost:3200"
	@echo "Loki       http://localhost:3100"
	@command -v open >/dev/null && open http://localhost:3000 || true

psql: ## open psql in the running database
	$(COMPOSE) exec db psql -U $${DB_USER} -d $${DB_NAME}

## ---- quality ----------------------------------------------------------------

test: ## run both test suites
	cd apps/web && npm test -- --run
	cd apps/api && $(MAKE) test

lint:
	cd apps/web && npm run lint
	cd apps/api && $(MAKE) lint
