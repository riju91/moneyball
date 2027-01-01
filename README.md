# Moneyball – personal expense tracker

Go + PostgreSQL backend, React (Vite + TypeScript) UI. See [docs/SPEC.md](docs/SPEC.md).

```
backend/   Go API (config/, migrations/, internal/, integration/)
ui/        React app
deploy/k8s Kubernetes manifests
```

## Run locally

1. **Postgres** – either use a local install: `make db-local` (creates role `moneyball`, databases `moneyball` and `moneyball_test`; set `PSQL=/path/to/psql` if not on PATH), or Docker: `make db-up`.
2. **Everything at once**: `make dev` starts the fake Google sign-in, the API and the UI together (Ctrl-C stops all three). Open http://localhost:5173. The API applies migrations on start. `make help` lists every target.
   - Your own administrator email: put `ADMIN_EMAIL=you@example.com` in a file called `.env.local` (gitignored), or run `make dev ADMIN_EMAIL=you@example.com`. Without it the administrator is `admin@example.com`.
   - Ports are `BACKEND_PORT` (8080), `UI_PORT` (5173) and `IDP_PORT` (9099). If one is busy, `make dev` says so; pick another with e.g. `make dev BACKEND_PORT=18080`.
   - One piece at a time: `make run-idp`, `make run-backend`, `make run-ui`. `make psql` opens the local database.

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

## Deploy on Render or Fly.io (single container)

The root `Dockerfile` builds the React UI and the Go API into **one image**: the API serves the UI itself (`MONEYBALL_SERVER_STATICDIR`), so there is one service, one domain and no CORS. It listens on `$PORT` (Render sets it) or `MONEYBALL_SERVER_PORT`. Migrations run on start.

Configuration is all environment variables (never commit them):

| Variable | Value |
|---|---|
| `MONEYBALL_DATABASE_HOST` / `_PORT` / `_USER` / `_PASSWORD` / `_NAME` | your PostgreSQL (e.g. Aiven) |
| `MONEYBALL_DATABASE_SSLMODE` | `require` (already set in `render.yaml` / `fly.toml`) |
| `MONEYBALL_AUTH_GOOGLE_CLIENTID` / `_CLIENTSECRET` / `_REDIRECTURL` | your Google OAuth client (see *Google sign-in* below). Without them nobody can sign in. |
| `MONEYBALL_AUTH_ADMINEMAILS` | comma-separated Google emails of the administrators |
| `MONEYBALL_AUTH_SESSIONTTL` / `MONEYBALL_AUTH_COOKIESECURE` | optional: session length (default `168h`) and Secure cookies (default `true`; only turn off for plain-http local development) |

**Render:** push the repo to GitHub, then Dashboard → New → Blueprint → select the repo. `render.yaml` defines the service; Render asks for the values marked `sync: false`. Free instances sleep when idle (first request is slow); use `plan: starter` to keep it awake.

**Fly.io:**
```bash
fly launch --no-deploy --copy-config
fly secrets set MONEYBALL_DATABASE_HOST=... MONEYBALL_DATABASE_PORT=... MONEYBALL_DATABASE_USER=... \
  MONEYBALL_DATABASE_PASSWORD=... MONEYBALL_DATABASE_NAME=... MONEYBALL_AUTH_GOOGLE_CLIENTID=... \
  MONEYBALL_AUTH_GOOGLE_CLIENTSECRET=... MONEYBALL_AUTH_GOOGLE_REDIRECTURL=https://<app>.fly.dev/api/v1/auth/google/callback \
  MONEYBALL_AUTH_ADMINEMAILS=you@gmail.com
fly deploy
```
Allow the platform to reach the database (e.g. in Aiven's IP allow-list). Build locally with `make docker-single`.

## Accounts and Google sign-in

Everything belongs to an **account** (a household, a team...). Each person is a **participant** of exactly one account, and can only see and change that account's data. **Administrators** (emails in `MONEYBALL_AUTH_ADMINEMAILS`) create and delete accounts, add or remove participants and their Google emails, and can open any account from the header menu. Nobody else can manage participants. People who are not added cannot sign in, even with a valid Google account.

Sign-in is Google OpenID Connect (authorization-code flow with PKCE, state and nonce; only verified emails). The server keeps the sessions itself: the browser holds a random token in an HttpOnly, SameSite cookie, only its hash is stored, and removing a participant or changing their email signs them out immediately. State-changing requests also need the `X-Requested-With` header (CSRF guard).

**One-time Google setup:** in [Google Cloud Console](https://console.cloud.google.com/apis/credentials) create an *OAuth client ID* of type *Web application*. Add the authorized redirect URI `https://<your-app>.onrender.com/api/v1/auth/google/callback` (and `http://localhost:5173/api/v1/auth/google/callback` if you want real Google sign-in locally). Put the client id and secret in the environment variables above, never in git.

**After the first deploy:** sign in with an administrator email, create an account, open it, add its categories, and add the participants with their Google emails. The existing data was moved into an account called **Default**: open it and set the Google email of each existing participant so they can sign in.

**Local development needs no Google account.** `config.local.yaml` points sign-in at a small built-in fake identity provider:
```bash
make dev    # fake Google on http://127.0.0.1:9099 (pick any email) + API + UI
```
The same thing by hand: `go run ./cmd/devoidc`, `go run ./cmd/server --config config/config.local.yaml` (both in `backend/`) and `npm run dev` (in `ui/`).
Sign in with `admin@example.com` (the placeholder administrator in `config.local.yaml`; override with `MONEYBALL_AUTH_ADMINEMAILS=you@example.com`) or with the email of a participant. The fake provider is not part of the server binary or the Docker image.

## Production database config (local only)

Production credentials live in `backend/config/config.secret.yaml`, which is gitignored and must never be committed. Run the API against it with `go run ./cmd/server --config config/config.secret.yaml` (from `backend/`).

