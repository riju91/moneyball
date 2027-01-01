.PHONY: help dev dev-google run-idp run-backend run-ui psql seed-demo seed-demo-rules check-ports db-up db-down db-local test test-unit test-integration test-ui build docker docker-single android-test android-apk android-release android-emulator android-run android-stop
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
	@grep -h -E '^[a-zA-Z_-]+:.*## ' Makefile | awk 'BEGIN {FS = ":.*## "} {printf "  make %-18s %s\n", $$1, $$2}'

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

# Real Google sign-in locally. Put your OAuth client in .env.local (gitignored):
#   GOOGLE_CLIENT_ID=...   GOOGLE_CLIENT_SECRET=...   ADMIN_EMAIL=you@example.com
# and add http://localhost:$(UI_PORT)/api/v1/auth/google/callback as an authorized redirect URI in Google Cloud.
GOOGLE_ENV := MONEYBALL_AUTH_GOOGLE_ISSUER=https://accounts.google.com \
  MONEYBALL_AUTH_GOOGLE_CLIENTID='$(GOOGLE_CLIENT_ID)' MONEYBALL_AUTH_GOOGLE_CLIENTSECRET='$(GOOGLE_CLIENT_SECRET)' \
  MONEYBALL_AUTH_GOOGLE_REDIRECTURL=http://localhost:$(UI_PORT)/api/v1/auth/google/callback

dev-google:       ## Like `dev`, but with real Google sign-in (needs GOOGLE_CLIENT_ID/SECRET, ADMIN_EMAIL in .env.local)
	@[ -n "$(GOOGLE_CLIENT_ID)" ] && [ -n "$(GOOGLE_CLIENT_SECRET)" ] || { \
	  echo "Set GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET in .env.local (see README: Real Google sign-in locally)"; exit 1; }
	@[ -n "$(ADMIN_EMAIL)" ] || { echo "Set ADMIN_EMAIL in .env.local: the Google address that should be the administrator"; exit 1; }
	@for p in $(BACKEND_PORT) $(UI_PORT); do \
	  if lsof -nP -iTCP:$$p -sTCP:LISTEN >/dev/null 2>&1; then \
	    echo "Port $$p is already in use. Stop that program, or pick another port, e.g. make dev-google BACKEND_PORT=18080"; exit 1; fi; done
	@cd ui && [ -d node_modules ] || npm install
	@echo ""
	@echo "  Open     http://localhost:$(UI_PORT)   (sign in with your real Google account)"
	@echo "  API      http://localhost:$(BACKEND_PORT)"
	@echo "  Admin    $(ADMIN_EMAIL)"
	@echo ""
	@trap 'kill 0' INT TERM EXIT; \
	  (cd backend && $(ADMIN_ENV) $(GOOGLE_ENV) MONEYBALL_SERVER_PORT=$(BACKEND_PORT) go run ./cmd/server --config config/config.local.yaml) & \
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
ANDROID_ENV = JAVA_HOME=$(or $(wildcard /opt/homebrew/opt/openjdk@17),$(JAVA_HOME)) \
  ANDROID_HOME=$(or $(wildcard /opt/homebrew/share/android-commandlinetools),$(ANDROID_HOME)) \
  PATH=$(or $(wildcard /opt/homebrew/opt/openjdk@17/bin),/usr/bin):$$PATH
android-test:     ## Android SMS app: run the parser's unit tests (no Android SDK needed beyond the JDK)
	cd android && $(ANDROID_ENV) ./gradlew :parser:test
android-apk:      ## Android SMS app: build the debug APK (android/app/build/outputs/apk/debug)
	cd android && $(ANDROID_ENV) ./gradlew :app:assembleDebug
android-release:  ## Android SMS app: build the UNSIGNED release APK; signing it is up to you
	cd android && $(ANDROID_ENV) ./gradlew :app:assembleRelease

# ---- Android emulator: rebuild and reload the app in one step ----
ANDROID_SDK := $(or $(wildcard /opt/homebrew/share/android-commandlinetools),$(ANDROID_HOME))
ANDROID_AVD ?= moneyball_test
ANDROID_PKG := app.moneyball.sms
ADB         := $(ANDROID_SDK)/platform-tools/adb
android-emulator: ## Start the emulator (ANDROID_AVD=moneyball_test) and wait until it has booted; does nothing if one is running
	@if [ "$$($(ADB) devices | grep -c -w device)" -gt 0 ]; then echo "An emulator or phone is already connected."; else \
	  [ -x "$(ANDROID_SDK)/emulator/emulator" ] || { echo "Android emulator not found under $(ANDROID_SDK); see the README's Android section."; exit 1; }; \
	  mkdir -p android/build; echo "Starting $(ANDROID_AVD)..."; \
	  (nohup $(ANDROID_SDK)/emulator/emulator -avd $(ANDROID_AVD) -no-snapshot > android/build/emulator.log 2>&1 &) ; \
	  $(ADB) wait-for-device; \
	  until [ "$$($(ADB) shell getprop sys.boot_completed 2>/dev/null | tr -d '\r')" = "1" ]; do sleep 2; done; \
	  echo "Emulator is up."; \
	fi
android-run: android-apk android-emulator ## Rebuild the debug app, start the emulator if needed, reinstall (keeps settings), grant SMS permissions and open it
	$(ADB) install -r android/app/build/outputs/apk/debug/app-debug.apk
	@for p in RECEIVE_SMS READ_SMS POST_NOTIFICATIONS; do $(ADB) shell pm grant $(ANDROID_PKG) android.permission.$$p; done
	$(ADB) shell am force-stop $(ANDROID_PKG)
	$(ADB) shell am start -n $(ANDROID_PKG)/.MainActivity
	@echo "In the app, use http://10.0.2.2:$(BACKEND_PORT) as the server address for a backend on this Mac."
android-stop:     ## Close the emulator
	$(ADB) emu kill
psql:             ## Open psql on the local dev database
	psql "$(LOCAL_DB)"

seed-demo:        ## Fill a demo account (ACCOUNT_ID=2) of the LOCAL db with a year of sample data for the charts (RESET=1 replaces it)
	psql "$(LOCAL_DB)" -v ON_ERROR_STOP=1 -v account_id=$(or $(ACCOUNT_ID),2) -v reset=$(or $(RESET),0) -f scripts/seed-demo.sql
seed-demo-rules:  ## Give a demo account (ACCOUNT_ID=2) of the LOCAL db its category rules; needs the demo categories (make seed-demo)
	psql "$(LOCAL_DB)" -v ON_ERROR_STOP=1 -v account_id=$(or $(ACCOUNT_ID),2) -f scripts/seed-demo-rules.sql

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
