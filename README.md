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
`GET /categories`, category/subcategory CRUD (categories have a `type`: `INCOME`, `EXPENSE` (default) or `INVESTMENT`), `GET /summary` (year-to-date, current-month and filtered totals; savings = income − expenses), CRUD on `/payment-methods` (cards carry bank, last 4 digits, nickname, owner, expiry, active flag) and `/participants`, `GET /payment-method-types`, plus `/healthz` and `/readyz`.
`POST/GET/PUT/DELETE /recurring-expenses[/{id}]` (create a weekly/monthly series of 2–52 entries; give an end date *or* a count (end date ≤ 2 years from the start); `PUT` bulk-edits all entries and can lengthen/shorten the series, `DELETE` removes it), `GET /categories/{id}`.
Required expense fields: `date`, `amount` (rupees), `categoryId`, `subcategoryId`; `paymentMethodId`, `paidById` (a participant) and `description` are optional.

## Deploy (Kubernetes)

`make docker`, push the images to your registry, edit the placeholders in `deploy/k8s/moneyball.yaml` (DB host, secret, ingress host, image names) and `kubectl apply -f` it.

## Production database config (local only)

Production credentials live in `backend/config/config.secret.yaml`, which is gitignored and must never be committed. Run the API against it with `go run ./cmd/server --config config/config.secret.yaml` (from `backend/`).

