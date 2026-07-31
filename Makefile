# SuperCalc — one entry point for every way of running the system.
#
#     make <category> <state>
#
#     categories:  frontend   backend   all
#     states:      local      dev       prod
#
#     make all dev           everything in Docker: Postgres, telemetry, both apps
#     make backend local     Go service on the host, in-memory repositories
#     make frontend prod     build the production web image
#
# Word order does not matter — `make dev all` is the same as `make all dev`.
# Omitting the category means `all`; omitting the state is an error, because
# there is no sensible default between "on my laptop" and "in Docker".

SHELL := /bin/bash

# Deliberately not spelled $(MAKE) at the call sites below: GNU make executes any
# recipe line containing the literal $(MAKE) even under `make -n`, so a dry run
# would really start the service. Going through another variable keeps recursion
# working and keeps `make -n` honest.
SUBMAKE := $(MAKE)

COMPOSE      := docker compose --env-file .env.docker
COMPOSE_PROD := $(COMPOSE) -f docker-compose.prod.yml
VERSION      ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT       ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)

CATEGORIES := frontend backend all
STATES     := local dev prod

CATEGORY := $(or $(firstword $(filter $(CATEGORIES),$(MAKECMDGOALS))),all)
STATE    := $(firstword $(filter $(STATES),$(MAKECMDGOALS)))

# A category with no state would otherwise succeed silently doing nothing.
ifneq ($(filter $(CATEGORIES),$(MAKECMDGOALS)),)
  ifeq ($(STATE),)
    $(error missing state: try `make $(CATEGORY) dev`  — states are $(STATES))
  endif
endif

.DEFAULT_GOAL := help
.PHONY: $(CATEGORIES) $(STATES) help \
        _frontend-local _backend-local _all-local \
        _frontend-dev _backend-dev _all-dev \
        _frontend-prod _backend-prod _all-prod \
        init require-env require-dev-stopped require-prod-stopped db down down-v logs-web logs-api logs-edge logs-otel obs psql \
        scale test coverage lint clean reinstall

# Files the repo needs but never commits, and the templates they come from.
# Adding a new one here is all it takes for `make init` to pick it up.
ENV_TEMPLATES := \
	.env.docker.example:.env.docker \
	apps/api/.env.example:apps/api/.env \
	apps/web/.env.local.example:apps/web/.env.local

help:
	@echo ""
	@echo "  make <category> <state>"
	@echo ""
	@echo "               frontend                  backend                     all"
	@echo "  local        vite + MSW, no Docker     go run, in-memory repos     both, on the host"
	@echo "  dev          web container + deps      api container + Postgres    everything in Docker"
	@echo "  prod         build the web image       build the api image         full stack behind nginx"
	@echo ""
	@echo "  Examples:  make all dev      make backend local      make frontend prod"
	@echo ""
	@echo "  First time here:  make init"
	@echo ""
	@echo "  Utilities:"
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN{FS=":.*?## "}{printf "    \033[36m%-12s\033[0m %s\n", $$1, $$2}'
	@echo ""

# Category words are markers: they carry the scope, the state target does the work.
$(CATEGORIES):
	@:

# Dispatch through a prerequisite rather than a recursive make call. CATEGORY is
# known at parse time, so this needs no recursion — which keeps `make -n` showing
# the command that would actually run.
local: _$(CATEGORY)-local
dev:   _$(CATEGORY)-dev
prod:  _$(CATEGORY)-prod

# Every Docker target depends on this. Compose's own message for a missing
# --env-file does not mention the command that creates the file, so fail earlier
# with the fix in the error.
require-env:
	@test -f .env.docker || { \
		echo ""; \
		echo "  .env.docker is missing — Docker targets read ports, the database"; \
		echo "  password and image tags from it."; \
		echo ""; \
		echo "      make init"; \
		echo ""; \
		exit 1; \
	}

# The two states are separate Compose projects — supercalc and supercalc-prod —
# and both publish the same observability ports. Starting one while the other
# runs fails with a bare "port is already allocated" from whichever container
# loses the race, which says nothing about the cause.
require-prod-stopped:
	@test -z "$$($(COMPOSE_PROD) ps -q 2>/dev/null)" || { \
		echo ""; \
		echo "  the prod stack is still running, and it holds the same ports."; \
		echo ""; \
		echo "      make down"; \
		echo ""; \
		exit 1; \
	}

require-dev-stopped:
	@test -z "$$($(COMPOSE) ps -q 2>/dev/null)" || { \
		echo ""; \
		echo "  the dev stack is still running, and it holds the same ports."; \
		echo ""; \
		echo "      make down"; \
		echo ""; \
		exit 1; \
	}

# ---- local: on the host, no Docker, no external dependencies ----------------
# The fastest inner loop. The frontend answers itself from MSW handlers, the
# service from in-memory repositories, so neither needs the other or a database.

_frontend-local:
	cd apps/web && npm run dev:local

# Delegated rather than inlined, so "how the service runs on the host" is defined
# once — and so apps/api/.env personal overrides apply here too.
_backend-local:
	$(MAKE) -C apps/api run-local

_all-local:
	@echo "→ web http://localhost:5173   api http://localhost:8080   (Ctrl-C stops both)"
	@# SUBMAKE, not $$(MAKE): make executes a whole recipe line containing the
	@# literal $$(MAKE) even under -n, and this line also starts the dev server.
	@trap 'kill 0' INT TERM; \
	( $(SUBMAKE) -C apps/api run-local 2>&1 | sed 's/^/[api] /' ) & \
	( cd apps/web && npm run dev:local 2>&1 | sed 's/^/[web] /' ) & \
	wait

# ---- dev: in Docker, against real dependencies ------------------------------
# Compose starts each service's dependencies on its own, so `make backend dev`
# also brings up Postgres — that is the point of the state, not a side effect.

_frontend-dev: require-env require-prod-stopped
	$(COMPOSE) up --build web

_backend-dev: require-env require-prod-stopped
	$(COMPOSE) up --build api

_all-dev: require-env require-prod-stopped
	@echo "→ web http://localhost:5173   api http://localhost:8080   grafana http://localhost:3000"
	$(COMPOSE) up --build

# ---- prod: the real artifacts -----------------------------------------------
# A single app in the production topology is not runnable on its own: nginx
# resolves both upstreams at startup and refuses to start without them. So for
# one app, prod means "does the artifact build", and `all` runs the full stack.

_frontend-prod: require-env require-dev-stopped
	$(COMPOSE_PROD) build web
	@echo "✓ web image built — run the whole stack with: make all prod"

_backend-prod: require-env require-dev-stopped
	VERSION=$(VERSION) COMMIT=$(COMMIT) $(COMPOSE_PROD) build api
	@echo "✓ api image built — run the whole stack with: make all prod"

_all-prod: require-env require-dev-stopped
	@echo "→ everything behind the edge: http://localhost:8080"
	VERSION=$(VERSION) COMMIT=$(COMMIT) $(COMPOSE_PROD) up --build

# ---- utilities ---------------------------------------------------------------

init: ## create the gitignored .env files from their .example templates
	@created=0; kept=0; \
	for pair in $(ENV_TEMPLATES); do \
		src="$${pair%%:*}"; dst="$${pair##*:}"; \
		if [ ! -f "$$src" ]; then \
			echo "  ! template missing: $$src"; continue; \
		fi; \
		if [ -e "$$dst" ]; then \
			echo "  · $$dst  — exists, left alone"; kept=$$((kept+1)); continue; \
		fi; \
		cp "$$src" "$$dst"; echo "  ✓ $$dst"; created=$$((created+1)); \
	done; \
	echo ""; \
	echo "  $$created created, $$kept left alone."; \
	echo "  init never overwrites: one of these holds your database password."; \
	if grep -q '^DB_PASSWORD=change-me-locally$$' .env.docker 2>/dev/null; then \
		echo ""; \
		echo "  → .env.docker still has the placeholder DB_PASSWORD."; \
		echo "    Fine on a laptop; change it anywhere it is reachable."; \
	fi; \
	echo ""; \
	echo "  Next:  make all dev"

reinstall: require-env ## refresh container dependencies after changing package.json
	@# The frontend's node_modules is an anonymous volume: it keeps the host's
	@# platform binaries from shadowing the container's. The cost is that it
	@# survives `up --build`, so a rebuilt image ships new dependencies while the
	@# container keeps mounting the old ones over them. This is the way out.
	$(COMPOSE) up -d --build --force-recreate --renew-anon-volumes web
	@echo "  container dependencies refreshed"

db: require-env ## start Postgres only, for running an app on the host against it
	$(COMPOSE) up -d db

down: require-env ## stop both states, keep the database volumes
	@# Both projects: after `make all prod` the dev project is empty, and a down
	@# that only covered one of them would leave ten containers running with
	@# nothing in the Makefile able to stop them.
	$(COMPOSE) down
	$(COMPOSE_PROD) down

down-v: require-env ## stop both states and DROP their database volumes
	$(COMPOSE) down -v
	$(COMPOSE_PROD) down -v

logs-web: require-env ## follow frontend container logs
	$(COMPOSE) logs -f web

logs-api: require-env ## follow service logs
	$(COMPOSE) logs -f api

logs-edge: require-env ## follow nginx edge logs (prod)
	$(COMPOSE_PROD) logs -f edge

logs-otel: require-env ## follow collector logs — first place to look when telemetry is missing
	$(COMPOSE) logs -f otel-collector

obs: ## open Grafana
	@echo "Grafana http://localhost:3000   Prometheus :9090   Tempo :3200   Loki :3100"
	@command -v open >/dev/null && open http://localhost:3000 || true

psql: require-env ## open psql in the running database
	$(COMPOSE) exec db psql -U $${DB_USER} -d $${DB_NAME}

scale: require-env ## make scale n=4 — rescale API replicas and re-resolve at the edge
	@test -n "$(n)" || (echo "usage: make scale n=<replicas>"; exit 1)
	$(COMPOSE_PROD) up -d --scale api=$(n) --no-recreate api
	@# nginx resolved the api hostname at startup, so it must restart to see them.
	$(COMPOSE_PROD) restart edge
	$(COMPOSE_PROD) ps

test: ## run both test suites
	$(SUBMAKE) -C apps/api test
	cd apps/web && npm test -- --run

coverage: ## run both suites with coverage and write HTML reports
	@echo "── service ──────────────────────────────────────────────"
	cd apps/api && go test -race -count=1 -coverprofile=coverage.out \
		-coverpkg=./internal/... ./... > /dev/null
	@cd apps/api && go tool cover -func=coverage.out | tail -1
	@cd apps/api && go tool cover -html=coverage.out -o coverage.html
	@echo ""
	@echo "── frontend ─────────────────────────────────────────────"
	cd apps/web && npm test -- --run --coverage
	@echo ""
	@echo "  apps/api/coverage.html"
	@echo "  apps/web/coverage/index.html"

lint: ## lint both apps
	$(SUBMAKE) -C apps/api lint
	cd apps/web && npm run lint

clean: ## remove build and test output from both apps
	rm -rf apps/web/dist apps/web/coverage apps/web/playwright-report \
	       apps/web/test-results apps/api/bin apps/api/.tmp
	@# Dependencies and Docker state are deliberately left alone: node_modules
	@# and the module cache are expensive to rebuild, and the database volume is
	@# `make down-v`, where deleting data is the stated purpose of the target.
	@echo "  build output removed. node_modules and Docker volumes untouched."
