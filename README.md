# Moneyball – personal expense tracker

Go + PostgreSQL backend, React (Vite + TypeScript) UI. See [docs/SPEC.md](docs/SPEC.md).

```
backend/   Go API (config/, migrations/, internal/, integration/)
ui/        React app
deploy/k8s Kubernetes manifests
```

## Run locally

1. **Postgres** – either use a local install: `make db-local` (creates role `moneyball`, databases `moneyball` and `moneyball_test`; set `PSQL=/path/to/psql` if not on PATH), or Docker: `make db-up`.
2. **Backend**: `make run-backend` → http://localhost:8080 (applies migrations and seeds default categories on start).
3. **UI**: `make run-ui` → http://localhost:5173 (proxies `/api` to the backend).

## Configuration

`backend/config/config.yaml` (deployable defaults), `config.local.yaml` (local dev DB), `config.test.yaml` (integration-test DB, name must end in `_test`).
Pick a file with `--config` or `MONEYBALL_CONFIG`. Env overrides: `MONEYBALL_DATABASE_{HOST,PORT,USER,PASSWORD,NAME,SSLMODE}`, `MONEYBALL_SERVER_PORT`, `MONEYBALL_LOG_LEVEL`.

## Tests

```bash
make test-unit          # Go unit tests
make test-integration   # API tests against Postgres (moneyball_test)
make test-ui            # Vitest
```

## API (prefix `/api/v1`)

`POST/GET/PUT/DELETE /expenses[/{id}]`, `GET /expenses?page&pageSize&categoryId&subcategoryId&dateFrom&dateTo&categoryType&paymentMethodId&paidById&sort`,
`GET /categories`, category/subcategory CRUD (categories have a `type`: `INCOME`, `EXPENSE` (default) or `INVESTMENT`), `GET /summary` (year-to-date, current-month and filtered totals; savings = income − expenses), CRUD on `/payment-methods` (cards carry bank, optional last 4 digits, nickname, owner, expiry, active flag) and `/participants`, `GET /payment-method-types`, plus `/healthz` and `/readyz`.
`POST/GET/PUT/DELETE /recurring-expenses[/{id}]` (create a weekly/monthly series of 2–52 entries; give an end date *or* a count (end date ≤ 2 years from the start); `PUT` bulk-edits all entries and can lengthen/shorten the series, `DELETE` removes it), `GET /categories/{id}`.
Required expense fields: `date`, `amount` (rupees), `categoryId`, `subcategoryId`; `paymentMethodId`, `paidById` (a participant) and `description` are optional.

## Deploy (Kubernetes)

`make docker`, push the images to your registry, edit the placeholders in `deploy/k8s/moneyball.yaml` (DB host, secret, ingress host, image names) and `kubectl apply -f` it.

**Export:** the *Export CSV* button on the Expenses page downloads every entry matching the current filters (`GET /api/v1/expenses/export`, spec section 24).

The **Analytics** page (`/analytics`) shows the savings totals and charts for the same filters as the Expenses page; filters follow you between the two (spec section 22). Its data comes from `GET /api/v1/analytics`.

The UI is responsive: on phones the expense list becomes cards, the filters collapse and the nav scrolls sideways (see spec §20).

## Android and iOS apps

Capacitor shells around the React UI (`ui/android`, `ui/ios`). They are thin clients: no local storage or API, everything goes to your deployed backend. Sign-in details are kept in memory only, so you sign in on each launch.

1. Deploy the backend first (below). The Render blueprint already allows the app origins (`MONEYBALL_SERVER_ALLOWEDORIGINS=capacitor://localhost,https://localhost`); on an existing service add that variable in the dashboard.
2. Point the build at it: `cp ui/.env.mobile.example ui/.env.mobile` and set `VITE_API_BASE_URL=https://<your-app>.onrender.com`.
3. Build and open the native project:
```bash
cd ui && npm install
npm run mobile:android   # needs Android Studio (JDK + Android SDK); then Run, or Build > Generate Signed APK
npm run mobile:ios       # needs Xcode; pick your team under Signing, then Run
```
After UI changes run `npm run mobile:sync`. iOS: a free Apple ID installs on your own iPhone (signing lasts 7 days); TestFlight or the App Store needs the paid developer account. Android: a signed APK can be installed directly, no Play Store account needed. Keep your signing keys and Apple credentials to yourself; they are not in this repo. Details: spec section 21.

## Deploy on Render or Fly.io (single container)

The root `Dockerfile` builds the React UI and the Go API into **one image**: the API serves the UI itself (`MONEYBALL_SERVER_STATICDIR`), so there is one service, one domain and no CORS. It listens on `$PORT` (Render sets it) or `MONEYBALL_SERVER_PORT`. Migrations run on start.

Configuration is all environment variables (never commit them):

| Variable | Value |
|---|---|
| `MONEYBALL_DATABASE_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_NAME` | your PostgreSQL (e.g. Aiven) |
| `MONEYBALL_DATABASE_SSLMODE` | `require` (already set in `render.yaml` / `fly.toml`) |
| `MONEYBALL_AUTH_USERNAME` / `MONEYBALL_AUTH_PASSWORD` | **set both**: turns on HTTP basic auth for the UI and API (health probes stay open). The app has no user accounts, so without this anyone with the URL can read and change your data. |

**Render:** push the repo to GitHub, then Dashboard → New → Blueprint → select the repo. `render.yaml` defines the service; Render asks for the values marked `sync: false`. Free instances sleep when idle (first request is slow); use `plan: starter` to keep it awake.

**Fly.io:**
```bash
fly launch --no-deploy --copy-config
fly secrets set MONEYBALL_DATABASE_HOST=... MONEYBALL_DATABASE_PORT=... MONEYBALL_DATABASE_USER=... \
  MONEYBALL_DATABASE_PASSWORD=... MONEYBALL_DATABASE_NAME=... MONEYBALL_AUTH_USERNAME=... MONEYBALL_AUTH_PASSWORD=...
fly deploy
```
Allow the platform to reach the database (e.g. in Aiven's IP allow-list). Build locally with `make docker-single`.

## Production database config (local only)

Production credentials live in `backend/config/config.secret.yaml`, which is gitignored and must never be committed. Run the API against it with `go run ./cmd/server --config config/config.secret.yaml` (from `backend/`).

