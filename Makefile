.PHONY: help dev run-idp run-backend run-ui psql check-ports db-up db-down db-local test test-unit test-integration test-ui build docker docker-single
.DEFAULT_GOAL := help

# Homebrew's Go, Node and (keg-only) PostgreSQL, so `make` works without editing your PATH
export PATH := /opt/homebrew/bin:/opt/homebrew/opt/postgresql@16/bin:$(PATH)

# ---- local settings (override on the command line, e.g. `make dev BACKEND_PORT=18080`) ----
BACKEND_PORT ?= 8080
UI_PORT      ?= 5173
IDP_PORT     ?= 9099
LOCAL_DB     ?= postgres://moneyball:moneyball@localhost:5432/moneyball
# Your own address as administrator. Keep it out of git: put `ADMIN_EMAIL=you@example.com`
# in a file called .env.local (gitignored), or pass it as `make dev ADMIN_EMAIL=you@example.com`.
-include .env.local
ADMIN_ENV   := $(if $(ADMIN_EMAIL),MONEYBALL_AUTH_ADMINEMAILS=$(ADMIN_EMAIL),)
ADMIN_SHOWN := $(if $(ADMIN_EMAIL),$(ADMIN_EMAIL),admin@example.com (placeholder from config.local.yaml))

help:             ## Show this list
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  make %-18s %s\n", $$1, $$2}'

# ---- run everything locally ----
dev: check-ports  ## Start fake Google + API + UI together (Ctrl-C stops all)
	@cd ui && [ -d node_modules ] || npm install
	@echo ""
	@echo "  Open     http://localhost:$(UI_PORT)"
	@echo "  API      http://localhost:$(BACKEND_PORT)"
	@echo "  Sign in  fake Google at http://127.0.0.1:$(IDP_PORT): type any email; administrator is $(ADMIN_SHOWN)"
	@echo ""
	@trap 'kill 0' INT TERM EXIT; \
	  (cd backend && go run ./cmd/devoidc) & \
	  (cd backend && $(ADMIN_ENV) MONEYBALL_SERVER_PORT=$(BACKEND_PORT) go run ./cmd/server --config config/config.local.yaml) & \
	  (cd ui && VITE_API_TARGET=http://localhost:$(BACKEND_PORT) npm run dev -- --port $(UI_PORT) --strictPort) & \
	  wait

check-ports:
	@for p in $(BACKEND_PORT) $(UI_PORT) $(IDP_PORT); do \
	  if lsof -nP -iTCP:$$p -sTCP:LISTEN >/dev/null 2>&1; then \
	    echo "Port $$p is already in use. Stop that program, or pick another port, e.g. make dev BACKEND_PORT=18080"; exit 1; fi; done

run-idp:          ## Only the fake Google sign-in provider
	cd backend && go run ./cmd/devoidc
run-backend:      ## Only the API with the local config (auto-migrates the local DB)
	cd backend && $(ADMIN_ENV) MONEYBALL_SERVER_PORT=$(BACKEND_PORT) go run ./cmd/server --config config/config.local.yaml
run-ui:           ## Only the UI dev server
	@cd ui && [ -d node_modules ] || npm install
	cd ui && VITE_API_TARGET=http://localhost:$(BACKEND_PORT) npm run dev -- --port $(UI_PORT) --strictPort
psql:             ## Open psql on the local dev database
	psql "$(LOCAL_DB)"

# ---- database ----
db-up:            ## Postgres via docker-compose
	docker compose up -d postgres
db-down:          ## Stop the docker-compose Postgres
	docker compose down
db-local:         ## Create role/databases on a locally installed Postgres
	./scripts/local-db-setup.sh

# ---- tests and builds ----
test: test-unit test-integration test-ui ## Run all tests
test-unit:        ## Go unit tests
	cd backend && go test ./...
test-integration: ## Go integration tests (needs Postgres + moneyball_test DB)
	cd backend && go test -tags integration -count=1 ./integration/...
test-ui:          ## UI tests
	cd ui && npm test

build:            ## Build the API binary and the UI
	cd backend && go build -o bin/server ./cmd/server
	cd ui && npm run build
docker:           ## Separate backend and UI images
	docker build -t moneyball-backend:latest backend
	docker build -t moneyball-ui:latest ui
docker-single:    ## One image with API + UI (what Render/Fly.io build)
	docker build -t moneyball:latest .
