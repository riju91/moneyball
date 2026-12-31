.PHONY: docker-single db-up db-down db-local run-backend run-ui test test-unit test-integration test-ui build docker

db-up:            ## Postgres via docker-compose
	docker compose up -d postgres
db-down:
	docker compose down
db-local:         ## Create role/databases on a locally installed Postgres
	./scripts/local-db-setup.sh

run-backend:      ## Run API with local config (auto-migrates)
	cd backend && go run ./cmd/server --config config/config.local.yaml
run-ui:
	cd ui && npm install && npm run dev

test: test-unit test-integration test-ui
test-unit:
	cd backend && go test ./...
test-integration: ## needs Postgres + moneyball_test DB (config/config.test.yaml)
	cd backend && go test -tags integration -count=1 ./integration/...
test-ui:
	cd ui && npm test

build:
	cd backend && go build -o bin/server ./cmd/server
	cd ui && npm run build
docker:
	docker build -t moneyball-backend:latest backend
	docker build -t moneyball-ui:latest ui
docker-single:     ## one image with API + UI (what Render/Fly.io build)
	docker build -t moneyball:latest .

