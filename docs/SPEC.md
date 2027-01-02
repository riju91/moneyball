# Moneyball – Personal Expense Tracker: Specification

Status: **Implemented v1**

## 1. Goals
A small, single-user web app to record and review personal expenses in INR.
- CRUD for expense entries.
- Paginated, filterable listing.
- Colourful, neat UI with a list page and an add/edit page.
- Runs locally against a local Postgres; later deployable to Kubernetes.

## 2. Repository layout (monorepo)
```
moneyball/
├── backend/            # Go service
│   ├── cmd/server/     # main.go
│   ├── internal/
│   │   ├── config/     # config loading
│   │   ├── domain/     # models + interfaces (repository, service)
│   │   ├── repository/ # postgres implementations
│   │   ├── service/    # business logic / validation
│   │   ├── handler/    # HTTP handlers + router
│   │   └── db/         # connection, migrations runner
│   ├── migrations/     # SQL migrations (embedded, built-in runner)
│   ├── config/
│   │   ├── config.yaml        # default / deployable config
│   │   ├── config.local.yaml  # local dev (DB: moneyball)
│   │   └── config.test.yaml   # integration tests (DB: moneyball_test)
│   └── Dockerfile
├── ui/                 # React + Vite + TypeScript frontend
│   └── Dockerfile      # nginx serving static build
├── deploy/k8s/         # Deployment, Service, ConfigMap, Secret, Ingress manifests
├── docs/SPEC.md
├── docker-compose.yml  # optional: local postgres only
└── README.md
```

## 3. Tech choices
| Concern | Choice |
|---|---|
| Backend | Go 1.22+, `net/http` + `chi` router, `pgx/v5` pool |
| DB | PostgreSQL 14+ |
| Migrations | Embedded SQL files applied on startup by a small built-in runner (`schema_migrations` table, advisory lock for multiple replicas) |
| Config | YAML file via `viper`/`yaml.v3`; env var overrides (e.g. `MONEYBALL_DB_PASSWORD`) for k8s Secrets |
| Frontend | React 18 + Vite + TypeScript, React Router, plain CSS (custom, colourful theme) |
| Tests | `testing` + `testify`; mocks via hand-written fakes; integration via real Postgres (separate test DB) |

## 4. Data model
**categories**: `id BIGSERIAL PK`, `name TEXT UNIQUE NOT NULL`, `color TEXT` (hex, for UI chips), `created_at`
**subcategories**: `id BIGSERIAL PK`, `category_id FK -> categories ON DELETE RESTRICT`, `name TEXT NOT NULL`, `UNIQUE(category_id, name)`
**expenses**:
- `id BIGSERIAL PK` (UUID is an alternative; see questions)
- `expense_date DATE NOT NULL`
- `payment_method TEXT NULL` – **optional**; when present it must be one of `UPI`, `CREDIT_CARD`, `DEBIT_CARD`, `CASH`, `NET_BANKING`, `WALLET`, `OTHER` (CHECK allows NULL). Empty string from clients is normalised to NULL.
- `amount_paise BIGINT NOT NULL CHECK (amount_paise > 0)` – stored in paise to avoid float errors; API exposes rupees as a decimal string/number with max 2 decimals
- `category_id FK NOT NULL`, `subcategory_id FK NOT NULL` (subcategory must belong to category – enforced via composite FK or service validation)
- `description TEXT` (optional note)
- `created_at`, `updated_at TIMESTAMPTZ`
- Indexes: `(expense_date)`, `(category_id)`, `(subcategory_id)`

Seed data: a default set of categories/subcategories (Food → Groceries/Dining/Snacks; Transport → Fuel/Cab/Public; Bills → Electricity/Internet/Phone; Shopping; Health; Entertainment; etc.).

## 5. API (JSON, prefix `/api/v1`)
Errors: `{ "error": { "code": "VALIDATION_ERROR", "message": "...", "fields": {...} } }` with proper 400/404/409/500 codes.

### Expenses
| Method | Path | Description |
|---|---|---|
| POST | `/expenses` | Create |
| GET | `/expenses/{id}` | Read one |
| PUT | `/expenses/{id}` | Full update |
| DELETE | `/expenses/{id}` | Delete (204) |
| GET | `/expenses` | Paginated list with filters |

Expense JSON:
```json
{ "id": 1, "date": "2026-12-20", "paymentMethod": "UPI" /* or null */, "amount": 450.50,
  "category": {"id": 1, "name": "Food"}, "subcategory": {"id": 3, "name": "Dining"},
  "description": "Dinner", "createdAt": "...", "updatedAt": "..." }
```
**Required fields:** `date`, `amount`, `categoryId`, `subcategoryId`. `paymentMethod` and `description` are optional.
Create/update request uses `categoryId` and `subcategoryId`.

List query params:
- `page` (default 1), `pageSize` (default 20, max 100)
- `categoryId`, `subcategoryId`, `dateFrom`, `dateTo` (inclusive, `YYYY-MM-DD`), `paymentMethod` (extra; `paymentMethod=NONE` matches entries with no payment method)
- `sort` (default `date_desc`; also `date_asc`, `amount_desc`, `amount_asc`)

List response:
```json
{ "items": [...], "page": 1, "pageSize": 20, "totalItems": 134, "totalPages": 7, "totalAmount": 56230.75 }
```
(`totalAmount` = sum over the filtered set, useful for the UI summary.)

### Reference data
| Method | Path | Description |
|---|---|---|
| GET | `/categories` | Categories with nested subcategories |
| POST/PUT/DELETE | `/categories`, `/categories/{id}` | Manage categories |
| POST/PUT/DELETE | `/categories/{id}/subcategories`, `/subcategories/{id}` | Manage subcategories |
| GET | `/payment-methods` | List of allowed payment methods |
| GET | `/healthz`, `/readyz` | Liveness / readiness (k8s probes; readyz pings DB) |

Deleting a category/subcategory that is referenced by expenses returns 409.

## 6. Backend design
Layered with interfaces for testability:
- `ExpenseRepository`, `CategoryRepository` (domain interfaces) → `postgres` implementations.
- `ExpenseService`, `CategoryService` interfaces → implementations holding validation/business rules, depending only on repository interfaces.
- Handlers depend on service interfaces.
- `Clock` interface for time-dependent logic (e.g. rejecting future dates, if desired).
- Graceful shutdown, structured logging (`slog`), request-ID + recover middleware, CORS configurable.

## 7. Configuration
`backend/config/config.yaml`:
```yaml
server: { port: 8080, readTimeout: 10s, writeTimeout: 10s, allowedOrigins: ["http://localhost:5173"] }
database: { host: localhost, port: 5432, user: moneyball, password: "", name: moneyball, sslmode: disable, maxConns: 10 }
log: { level: info }
```
- Config file path via `--config` flag or `MONEYBALL_CONFIG`; env vars override any value (`MONEYBALL_DATABASE_PASSWORD`).
- `config.local.yaml` is the local-testing copy (local DB, separate `moneyball_test` DB for integration tests).
- In k8s: ConfigMap mounts the YAML, Secret supplies the DB password via env.

## 8. UI
Colourful but tidy: vibrant gradient header, card-based layout, coloured category chips (colour from category), payment-method badges (shown as a muted "—" when not set), responsive.
- **List page (`/`)**: table/cards of expenses (date, category chip, subcategory, payment badge, amount ₹ in Indian grouping e.g. ₹1,23,456.00). Filter bar: category, subcategory (dependent on category), date range; summary of filtered total; pagination controls; "Add expense" button. **Clicking a row opens `/expenses/:id/edit`.**
- **Add page (`/expenses/new`) / Edit page (`/expenses/:id/edit`)**: same form – date, amount, category and subcategory (filtered by category) are required; payment method ("Not specified" option) and description are optional. Edit page also has Delete (with confirm). Inline validation, toast on success, returns to list preserving filters.
- Category/subcategory management UI is **out of scope for v1** unless requested (managed via API/seed) – see questions.

## 9. Testing
- **Unit tests**: service layer with fake repositories; handler tests with `httptest` and fake services; validation, pagination maths, filter parsing.
- **Integration tests**: build tag `integration`; run against the real Postgres test DB (from `config.local.yaml`), apply migrations, truncate between tests, exercise all APIs end-to-end through the HTTP router (CRUD, pagination, each filter and combinations, 404/400/409 cases).
- Frontend: a few component/unit tests with Vitest + Testing Library (form validation, list rendering).
- `make test`, `make test-integration`.

## 10. Local development
- `make db-up` (docker-compose Postgres) **or** use an existing local Postgres; `make migrate`, `make run-backend`, `make run-ui`.
- UI dev server proxies `/api` to `localhost:8080`.

## 11. Deployment (Kubernetes) – readiness only for v1
- Multi-stage Dockerfiles for backend (distroless) and UI (nginx).
- Manifests under `deploy/k8s/`: Deployments, Services, ConfigMap, Secret template, Ingress (UI at `/`, API at `/api`), probes on `/healthz` `/readyz`.
- Postgres in k8s is assumed external/managed or provided separately; DB settings come from ConfigMap/Secret.

## 12. Non-goals (v1)
Authentication/multi-user, recurring expenses, budgets, charts/reports, multi-currency, receipts upload, CSV import/export.

## 13. Decisions (resolved questions)
- Frontend: React + Vite + TypeScript.
- Categories/subcategories: seeded in DB and managed via API only; no management UI in v1.
- Auth: none (single user); protect at ingress/network level when deployed.
- Postgres: docker-compose provided as an optional convenience; a locally installed Postgres works via config.
- Remaining defaults (BIGSERIAL ids, amounts stored in paise, `chi` + `pgx`, built-in migration runner) stand unless changed.

## 14. v1.1 additions

### 14.1 Recurring expenses
- New table `recurring_expenses` (`id`, `frequency` WEEKLY|MONTHLY, `start_date`, `occurrences` 2..52, plus the shared expense fields: `amount_paise`, `payment_method` (nullable), `category_id`, `subcategory_id`, `description`, timestamps; same category/subcategory composite FK).
- New nullable column `expenses.recurring_expense_id` → `recurring_expenses(id) ON DELETE CASCADE`. NULL = ordinary expense.
- Occurrence dates: occurrence *i* (0-based, *i* < `occurrences`) is `start + 7·i days` (weekly) or `start + i months` (monthly, day clamped to month end, always computed from the start date: 31 Jan → 28 Feb → 31 Mar). The start date is occurrence 0, so `occurrences` is the total number of entries.
- Limits: `occurrences` must be between 2 and 52 (53+ is rejected with 400).
- API:
  - `POST /api/v1/recurring-expenses` – body `{startDate, frequency, occurrences, amount, paymentMethod?, categoryId, subcategoryId, description?}`; creates the template and all entries in one transaction; 201 with the series and its entries.
  - `GET /api/v1/recurring-expenses/{id}` – series with its current entries.
  - `PUT /api/v1/recurring-expenses/{id}` – **bulk edit**: body `{amount, paymentMethod?, categoryId, subcategoryId, description?}` applied to the template and *all* of its entries (dates/frequency/count are not changed; this overwrites individual edits to those fields).
  - `DELETE /api/v1/recurring-expenses/{id}` – deletes the series and **all** its entries.
- Entries of a series remain normal expenses: `PUT`/`DELETE /expenses/{id}` change or remove just that entry (the series row is kept; deleting individual entries does not change `occurrences`). Expense responses include `recurringExpenseId` (null for ordinary expenses).
- UI: on *Add expense*, a "Repeat this expense" checkbox reveals frequency and number of times (1–52 validated) and relabels the date as "Start date", with a preview of the generated dates. On the edit page of a series entry a banner offers "Apply to all entries in series" and "Delete entire series"; the normal Save only changes that entry. List rows show a 🔁 marker.

### 14.2 Add subcategory from the expense form
The subcategory dropdown has a "+ Add new subcategory…" option; choosing it reveals an inline name field that calls `POST /categories/{id}/subcategories`, then selects the new subcategory.

### 14.3 Category management page
New `/categories` page (nav link "Categories") with full CRUD for categories (name, colour) and subcategories. Backend adds `GET /categories/{id}` to the existing category/subcategory endpoints. Deleting a category that still has subcategories, or either kind that is used by expenses/series, returns 409 and the UI shows the reason.

### 14.4 Series length: end date, extending and shrinking (v1.2)
- **Creating:** supply **exactly one** of `occurrences` (2–52) or `endDate`. With `endDate`, entries are generated for every scheduled date on or before it (so the last entry is the last scheduled date ≤ `endDate`). Rules: `endDate` must be no more than **2 years after `startDate`**, must yield at least 2 entries, and — because the 52-entry cap still applies — must yield at most 52 (a weekly series therefore can't actually span the full 2 years; a monthly one can, up to 25 entries). Supplying both or neither is a 400.
- **Editing the series:** `PUT /recurring-expenses/{id}` keeps the bulk field edit (amount, category, subcategory, payment method, description — applied to all entries) and additionally accepts **optionally one of** `occurrences` or `endDate` to resize the series using the same rules (relative to the series' original `startDate`/`frequency`):
  - *Increase:* new entries are appended for the new scheduled dates after the series' current last scheduled date, with the (just-updated) template values.
  - *Decrease:* every entry of the series dated after the new last scheduled date is deleted.
  - Entries the user already deleted individually are not recreated; below 2 entries is rejected (delete the series instead).
- Series responses include the derived `endDate` (last scheduled date for the current `occurrences`).
- UI: the *Add* form offers "Ends: after N times | on date" (end date input limited to start + 2 years); the series banner on an entry's edit page has the same control to change the length, with a note of how many entries will be added/removed.

## 15. Category types and savings summary (v1.3)
- **Type:** every category has a `type`: `INCOME`, `EXPENSE` (default) or `INVESTMENT` (`categories.type`, CHECK-constrained; existing categories become `EXPENSE`). Entries are still rows in `expenses`; their type is that of their category, so income is recorded as an entry in an income category. Seed adds starter categories: *Salary*, *Other Income* (income) and *Investments* (investment).
- **API:** `POST/PUT /categories` accept optional `type` (create: default `EXPENSE`; update: omitted = unchanged). Category and expense responses include `type`. **Changing a category's type is rejected with 409 while it has any expenses or recurring series.**
- **Savings:** `total savings = income − expenses`. Investments are *part of* savings (not subtracted) and reported as an "of which invested" figure.
- **Summary:** `GET /api/v1/summary?today=YYYY-MM-DD&<list filters>` returns `{ytd, month, filtered}`, each `{income, expense, investment, savings}` (rupees):
  - `ytd`: 1 Jan of `today`'s year → `today`;
  - `month`: the whole calendar month of `today` (including scheduled future entries);
  - `filtered`: the supplied list filters (category, subcategory, dateFrom/dateTo, paymentMethod), all-time when none.
  `ytd` and `month` ignore the list filters. `today` defaults to the server's UTC date; the UI sends the browser's local date.
- **UI:** the list page's totals area becomes three panels (Year to date · This month · Current filters), each showing income, expenses, **savings** and "of which invested". The category form/page gets a type selector; list amounts are coloured by type (income green with +, investment blue).

## 16. Participants and payment methods (v1.4)
Supersedes the text `payment_method` column described in §4/§5.

**Tables** (migration `005`)
- `participants` (`id`, `name` – required, unique case-insensitively, ≤100 chars, timestamps). Seeded: **Riju**, **Maddy**.
- `payment_methods` (`id`, `type` UPI | CASH | NET_BANKING | CREDIT_CARD | DEBIT_CARD | WALLET | OTHER, `bank_name`, `last4`, `nickname`, `belongs_to` → `participants` (nullable = shared), `expiry_date` (nullable), `is_active` default true, timestamps).
  - Cards (`CREDIT_CARD`, `DEBIT_CARD`) **require** `bank_name`; `last4` is optional, and when given must be exactly 4 digits (it is rejected on other types). Nickname, owner and expiry are always optional.
  - Display name = nickname, else `"<bank> <type>"`, followed by `••<last4>` when set (e.g. `HDFC Bank Credit Card ••1234`).
  - Seeded: UPI, Cash, Net Banking (shared), one credit card (HDFC Bank ••1234, Riju, exp. 2028-08-31, nickname "Riju's credit card") and one debit card (SBI ••5678, Maddy, exp. 2027-11-30, nickname "Maddy's debit card"). The card details are placeholders to be edited.
- `expenses` and `recurring_expenses`: the old text `payment_method` column is **replaced** by `payment_method_id` → `payment_methods` (nullable, `ON DELETE RESTRICT`), and a new `paid_by_id` → `participants` (nullable, `ON DELETE RESTRICT`) records **who paid**. Both stay optional, so the required expense fields are unchanged (`date`, `amount`, `categoryId`, `subcategoryId`).
- Migration of existing data: each old text value maps to the first payment method of that type (`WALLET`/`OTHER` get a method created only if used); `paid_by_id` is left empty for existing rows.

**API**
- Expenses and series: request fields `paymentMethodId` and `paidById` (ids or `null`); responses embed `paymentMethod: {id, name, type} | null` and `paidBy: {id, name} | null`. A series applies both to every entry (bulk edit and extension included).
- List/summary filters: `paymentMethodId=<id>` or `paymentMethodId=none` (entries without one), and `paidById=<id>`. The old `paymentMethod=<TYPE>` filter is removed.
- `GET /payment-method-types`: the allowed types. `/payment-methods` (`GET ?active=true`, `POST`, `GET|PUT|DELETE /{id}`) and `/participants` (`GET`, `POST`, `GET|PUT|DELETE /{id}`) are full CRUD. Payment method bodies: `{type, bankName?, last4?, nickname?, belongsToId?, expiryDate?, isActive?}` (`isActive` defaults to true).
- Rules: duplicate participant name → 409; deleting a participant that owns a payment method or paid an entry → 409; deleting a payment method used by any entry or series → 409 ("mark it inactive instead"); unknown `paymentMethodId`/`paidById`/`belongsToId` → 400.
- **Inactive methods** cannot be chosen for new entries or series, nor switched to on an existing entry; an entry or series that already uses one may keep it when edited.

**UI**
- Add/Edit form: *Payment method* (active methods, labelled with the owner; "Not specified") and *Paid by* (participants; "Not specified"). Picking a method that belongs to someone pre-fills *Paid by* when it is still empty. An entry's current method stays selectable even if it has since been deactivated. The series "apply to all" action also applies payer and method.
- List: new *Paid by* column and *Payment method* / *Paid by* filters (the method filter includes "Not specified" and inactive methods so old entries can be found); the "current filters" totals follow them.
- `/payment-methods`: create/edit form (last-4 field only for cards), cards showing owner, expiry and *Inactive* / *Expired* flags, one-click activate/deactivate, delete. `/participants`: add, rename, delete. Server explanations for blocked deletes and duplicates are shown as toasts.

## 17. Default list filter (v1.5)
Opening the expense list with no filters in the URL redirects to **the current month, from the 1st until today** (`dateFrom`/`dateTo` are written into the URL, so the list, the "Current filters" totals panel and the date inputs agree). *Clear* shows all time and records it as `all=1` in the URL, so it survives reloads and back navigation from the edit page; emptying the last filter by hand does the same. A *This month* button restores the default. Year-to-date and this-month panels are unaffected.

## 18. Category type filter (v1.6)
- List and summary accept `categoryType=INCOME|EXPENSE|INVESTMENT` (case-insensitive; anything else is a 400). It combines with every other filter (an incompatible category simply yields no rows) and drives the "Current filters" totals; the year-to-date and this-month panels still ignore filters.
- Dashboard: a *Type* filter ("All types", Income, Expense, Investment) sits before *Category*. Choosing a type narrows the category list to that type and drops a selected category of another type; a selected category of the same type is kept. The type is kept in the URL like the other filters.

## 19. Single-container deployment (Render / Fly.io) (v1.7)
- **One image:** the root `Dockerfile` builds the UI and the API; the API serves the built UI from `server.staticDir` (`MONEYBALL_SERVER_STATICDIR`). Real files are served as-is (`/assets/*` cached for a year), every other `GET` falls back to `index.html` so client-side routes survive a reload; unknown `/api/*` paths and non-GET requests stay JSON 404s. Same origin, so no CORS. The Kubernetes manifests and the separate backend/UI Dockerfiles still work.
- **Port:** `MONEYBALL_SERVER_PORT`, else the platform's `PORT`, else the file/default 8080.
- **Optional basic auth (superseded by section 25, which replaces it with Google sign-in):** when `MONEYBALL_AUTH_USERNAME` and `MONEYBALL_AUTH_PASSWORD` are both set, every route except `/healthz` and `/readyz` requires HTTP basic auth (constant-time comparison; 401 + `WWW-Authenticate`). Setting only one is a startup error. Without them the server logs a warning that it is open. Credentials come from the environment, not the config file.
- **Secrets:** `.dockerignore` files keep `config.secret.yaml`, local and test configs out of every image; `render.yaml` and `fly.toml` contain no credentials.

## 20. Mobile layout (v1.8)
Breakpoints: tablet ≤ 900px, phone ≤ 760px. Desktop is unchanged.
- **Phones:** 16px inputs (stops iOS zoom-on-focus), 44px touch targets, safe-area insets, `viewport-fit=cover`.
- **Header:** brand on top, nav as a horizontally scrollable strip; *+ Add expense* becomes a floating button (hidden on form pages so it never covers Save/Cancel).
- **Dashboard:** the three totals panels swipe sideways (scroll-snap); filters collapse behind a *Filters* button with a count of active filters (date range counts once); each expense is a card (date/amount, category/subcategory, payment method/payer, description) instead of a table row, empty optional fields hidden.
- **Forms and manage pages:** single column, sticky primary action at the bottom, full-width stacked buttons; category and payment-method cards wrap their actions.

## 21. Android and iOS apps (v1.9, removed)
The Capacitor-based Android and iOS apps were removed in v3.1: the `ui/android`, `ui/ios` and `ui/assets` projects, the Capacitor packages, the `mobile` build mode and the native file-sharing path. Moneyball is a web app only; phones use it in the browser (section 20 covers the phone layout). The backend's CORS allow-list (`MONEYBALL_SERVER_ALLOWEDORIGINS`) stays as a generic setting and is not needed when the UI is served by the API.

## 22. Analytics page (v2.0)
- **Page:** `/analytics`, linked in the nav. It holds the savings panels that used to sit on the Expenses page (*Year to date*, *This month*, *Current filters*; semantics unchanged, see section 15) and charts. The Expenses page now shows only the filters and the list, plus an entry count.
- **Shared filters:** both pages use the same filter bar and the same URL query (type, category, subcategory, date range, payment method, paid by, `all=1`). Both default to the current month. The nav links carry the current filters (pagination excluded) from one page to the other, and remember them while you visit other pages.
- **Charts** (hand-drawn SVG, no chart library; accessible labels, tooltips, legends):
  - *Monthly trend*: income, expenses and investments per month (latest 36 months).
  - *By category*: donut of the largest 6 categories, the rest grouped as "Other", with amount and share.
  - *By payment method* and *by who paid*: horizontal bars; entries without a method or payer appear as "Not specified".
  - The three breakdowns describe one category type: the type filter if set, otherwise expenses; titles say "Spending", "Income" or "Investments".
- **API:** `GET /api/v1/analytics` takes the same filters as the list (pagination ignored) and returns `breakdownType`, `byCategory` (with colour), `byPaymentMethod`, `byPaidBy` (each `{id, name, amount, count}`, largest first, `id: null` = not specified) and `monthly` (`{month: "YYYY-MM", income, expense, investment}`, oldest first). Empty results are empty arrays. Invalid filters return 400.

## 23. Category type on the expense form (v2.1)
The add/edit expense form has a *Category type* dropdown (Income, Expense, Investment; default Expense) before *Category*. The category list shows only categories of the chosen type (the "(Income)" suffix is gone, the type is explicit). Changing the type clears a selected category and subcategory of another type. If a type has no categories the form says so with a link to the Categories page. Editing an entry opens with its category's type selected. The type itself is not stored on the entry: it is the category's type, so the API is unchanged.

## 24. CSV export (v2.2)
- **API:** `GET /api/v1/expenses/export` takes the same filters and `sort` as the list (page and pageSize are ignored) and streams **every** matching entry as a download: `text/csv; charset=utf-8`, `Content-Disposition: attachment`, `Cache-Control: no-store`, behind the same basic auth as the rest. Rows are read in pages of 100, so large exports do not load into memory.
- **Format:** UTF-8 with a byte order mark (Excel reads ₹ and accents correctly). Columns: `ID, Date (YYYY-MM-DD), Type, Category, Subcategory, Payment method, Paid by, Amount (INR), Description, Recurring (Yes/No)`. Amounts are plain numbers with two decimals; a missing payment method or payer is blank. An empty result is just the header row.
- **Spreadsheet safety:** text cells starting with `=`, `+`, `-`, `@`, tab or carriage return are prefixed with an apostrophe so Excel and Sheets never run them as formulas. Commas, quotes and newlines are CSV-quoted.
- **Errors:** invalid filters and a failure on the first read return the normal JSON error. If the database fails after the download has started, the connection is aborted so the client sees a failed download instead of a silently truncated file.
- **UI:** an *Export CSV* button above the list (shown when there are entries) downloads the current filters. The file is named after the date range, e.g. `moneyball-expenses-2026-12-01_to_2026-12-31.csv`. A toast confirms the count or shows the error.

## 25. Accounts and Google sign-in (v3.0)
- **Accounts:** a new `accounts` table (`id`, `name`, unique ignoring case). Every data table (`categories`, `subcategories`, `participants`, `payment_methods`, `expenses`, `recurring_expenses`) gets `account_id NOT NULL` referencing it. Names that were globally unique (categories, participants) are now unique **per account**.
- **Database-level isolation:** links between rows are composite foreign keys `(x_id, account_id)` → `parent(id, account_id)`, so the database itself refuses an expense that points at another account's category, subcategory, payment method, payer or series, a payment method owned by another account's participant, and a subcategory under another account's category. A bug in application code therefore cannot mix accounts.
- **Migration 006:** creates an account named **Default** and moves all existing rows into it; existing participants get no email until an administrator sets one. New accounts start empty.
- **Participants:** one participant belongs to exactly one account; an account has many. A participant has an optional, lower-cased `email` (their Google address, unique across all accounts). No email means they cannot sign in.
- **Roles:** an **administrator** is a Google email listed in `auth.adminEmails` (environment `MONEYBALL_AUTH_ADMINEMAILS`). Administrators manage accounts (`/api/v1/accounts`: list with participant counts, create, rename, delete) and participants (create, edit including the email, delete), and choose which account they work in (`POST /api/v1/auth/account`, remembered for that session only). An administrator who is also a participant starts in their own account. A **participant** is pinned to their account and has full access to its data (expenses, series, categories, payment methods, analytics, export) but cannot manage participants or accounts. Everything else returns 401 (not signed in), 403 (not allowed) or 404 (another account's record, indistinguishable from a missing one).
- **Account context:** the repositories read the account from the request context and every query filters by it (`ACCOUNT_REQUIRED`, 409, when an administrator has not chosen one). Deleting an account needs the exact name as `?confirmName=` and removes all of its data and signs out its participants, in one transaction.
- **Sign-in:** Google OpenID Connect, authorization-code flow with PKCE (S256), `state` and `nonce`; the ID token's signature, issuer, audience, expiry, nonce and `email_verified` are all checked. The callback admits the person only if the email is an administrator's or belongs to a participant; otherwise they land on the sign-in page with an explanation and receive no session. `?next=` is honoured only for same-site paths.
- **Sessions:** a random 32-byte token in an HttpOnly, SameSite=Lax cookie (`__Host-` prefixed and Secure in production); only its SHA-256 hash is stored in `sessions`, with an expiry (default 7 days). The session is re-evaluated on every request, so removing a participant, clearing or changing their email or removing an administrator takes effect at once. Sign-out deletes the session server-side.
- **CSRF and headers:** state-changing requests need `X-Requested-With: moneyball`; CORS never allows credentials. Responses carry nosniff, frame-deny, referrer, permissions and content-security policies, `Cache-Control: no-store` on the API, and HSTS when cookies are Secure.
- **Basic auth removed:** `MONEYBALL_AUTH_USERNAME` / `_PASSWORD` no longer exist; the server warns at start-up if they are still set.
- **Configuration:** `auth.google.{clientId,clientSecret,redirectUrl}`, `auth.adminEmails`, `auth.sessionTtl`, `auth.cookieSecure`, each with a `MONEYBALL_AUTH_*` environment variable. The server starts without Google settings (and logs a warning), but nobody can sign in.
- **Local development:** `cmd/devoidc` is a small OpenID Connect provider for development and tests (not in the server binary or image). The integration tests run the real sign-in flow against it, including forged, expired, wrong-audience, wrong-nonce and unverified tokens.
- **UI:** a sign-in page with *Continue with Google* (with a clear message for each failure); a header showing the account (administrators get an account switcher and an *Accounts* page for create, rename, open and delete with typed-name confirmation), the user's name and *Sign out*; the participants page gains the Google email (editable by administrators only); every page reloads when the account changes. An administrator with no account is taken to the accounts page.


## 26. Rate limiting and dependency fixes (v3.2)
- **Limits:** a token bucket per client address, in memory. Three limits, each a rate per minute with a burst of a third of it (at least 5): sign-in start and callback (default 10), all `/api/v1` requests (300), CSV export (10). Over the limit: `429`, error code `RATE_LIMITED` and `Retry-After`. The API limit is checked before sign-in, so it also protects session lookups. `/healthz`, `/readyz` and the static app are not limited. A negative setting turns a limit off; the zero value of `Limits` (used by most tests) is off.
- **Client address:** the server no longer uses chi's `RealIP` middleware, which believed `X-Forwarded-For` from anyone. The address comes from the TCP peer, or, behind a proxy, from `server.clientIPHeader` (a header the platform overwrites, e.g. `Fly-Client-IP`) or `server.trustedProxyHops` (the entry that many places from the right of `X-Forwarded-For`, which our own proxy wrote). Invalid or missing values fall back to the peer. IPv6 clients are counted per /64. Undercounting hops is safe (visitors share a bucket); overcounting is not (a client-forged entry could be chosen), which is why Render uses 1.
- **Bounded memory:** idle buckets are dropped after 10 minutes; past 50,000 tracked clients, new clients are let through untracked rather than refusing everyone.
- **Limits of the design:** counts are per server instance, so several replicas each allow the full rate. It slows abuse and crawling; it is not a defence against a large distributed attack, which needs a CDN or the platform's own protection.
- **Dependencies:** `go-jose` upgraded from 4.1.3 to 4.1.6, fixing four advisories (GO-2026-6813, -6812, -6810 and -4945) that were reachable through ID-token verification. `govulncheck` reports none.

## 27. Draft expenses and API keys (v3.3)
Another app (an SMS reader, a bank feed, a receipt scanner) can send expenses it found; people review them before they count.
- **Keys, not sessions:** the other app authenticates with an API key, `Authorization: Bearer mb_…`. A key belongs to one account and opens exactly two routes, `POST /api/v1/integrations/drafts` and `GET /api/v1/integrations/drafts/{id}` (only drafts that key created). It opens nothing else, and a sign-in cookie does not open these routes. The routes sit outside the CSRF check, since a Bearer header is not sent by a browser on its own.
- **Managing keys (administrators only):** `GET/POST /api/v1/api-keys`, `DELETE /api/v1/api-keys/{id}` (revoke: **the row is deleted**, so a revoked key leaves nothing behind and a second `DELETE` is `404`). The secret is `mb_` + 32 random bytes (base64url), returned once on creation; only its SHA-256 is stored, plus an 8-character prefix for recognising keys and `last_used_at` (updated at most once a minute). At most 20 active keys per account. Revoking takes effect immediately; drafts the key already sent stay (they just no longer name a key). The list and the limit only ever see live keys, so rows revoked before keys were deleted (a `revoked_at` value, kept in the table) stay unusable, unlisted and uncounted until someone removes them.
- **Table `draft_expenses`** (migration 007): date and amount (paise, > 0) are required; category, subcategory, payment method and payer are optional links; `source` (defaults to the key's name, ≤ 64), `external_id` (optional, ≤ 200), the sender's own wording as `hint_*` columns, `status` (`PENDING`, `APPROVED`, `DISCARDED`), `expense_id`, timestamps. A subcategory requires a category. Composite foreign keys keep every link inside the account, and `ON DELETE SET NULL (column)` means deleting a category, method or participant is never blocked by a draft (this needs PostgreSQL 15 or newer).
- **Sending:** `POST /api/v1/integrations/drafts` with `date`, `amount` (rupees, at most 2 decimals) and optionally `categoryId` / `category`, `subcategoryId` / `subcategory`, `paymentMethodId` / `paymentMethod`, `paymentMethodType` (+ `paymentMethodLast4`), `paidById` / `paidBy`, `description`, `source`, `externalId`. An id must exist in the key's account (else 400). A name is matched ignoring case and surrounding space, only within the key's account; a name that matches nothing (or several things) is **not** an error: it is stored as a hint and shown at review. A subcategory name is searched under the matched category, or across all categories only when no category was given and exactly one matches. Only active payment methods match. `201` with the draft, or `200` with `duplicate: true` when `(source, externalId)` was already sent, so the sender can retry safely. At most 1000 pending drafts per account (`409` beyond that).
- **Reviewing (any participant of the account):** `GET /api/v1/drafts` (pending only, newest first, paged), `GET/PUT/DELETE /api/v1/drafts/{id}`, `POST /api/v1/drafts/{id}/approve`. Editing accepts the same rules as an expense but keeps a draft partial (only date and amount are needed to save). Approving needs a category and subcategory (and an active payment method if one is set), creates the expense in one transaction under a row lock (so two clicks make one expense), and returns it. Discarding marks the draft `DISCARDED` (see the next point).
- **Reviewed drafts are tombstones:** once approved or discarded a draft's links, description and hints are cleared and it leaves the review list, but its `(source, externalId)` stays taken. A sender that retries later gets `duplicate: true` with the final status and `expenseId`, so a discarded draft never comes back. Deleting an account removes its drafts and keys.
- **UI:** a **Drafts** page with a badge in the navigation showing how many are waiting (table on desktop, cards on phones): amber text marks what the sender called something that did not match. Approve is disabled until a category and subcategory are set. Clicking a draft opens a review form like the expense form, with the sender's wording shown under each empty field; *Save draft*, *Add to expenses* (saves, then approves) and *Discard*. Administrators also get an **API keys** page: create a key (shown once, with a copy button and a ready-made `curl` example), list keys with last-used time, revoke.
- **Vite dev proxy:** it now matches `^/api/` instead of `/api`, so the UI route `/api-keys` is no longer sent to the backend when loaded directly or reloaded (production was never affected).

### 27.1 Naming a payment method by type and card digits (v3.4)
A sender that knows the kind of instrument but not the name (an SMS reader only sees "credit card ending 1234") can send `paymentMethodType` (`UPI`, `CASH`, `NET_BANKING`, `CREDIT_CARD`, `DEBIT_CARD`, `WALLET`, `OTHER`, case-insensitive) and, for cards, `paymentMethodLast4` (exactly four digits). Resolution order for the payment method: `paymentMethodId`, then `paymentMethod` (a name: nickname or full label, exactly one active match), then the type (and digits): exactly one **active** method of that type, and for cards also with those last four digits; digits are ignored for non-card types. A type that matches none or several methods is **not** an error: it is stored as a hint, for example `Credit Card ••5566`, which the reviewer sees. An unknown type or digits that are not four digits are a `400`, because that is a bug in the sender, not imperfect data. Inactive methods never match, and only the key's own account is searched.

### 27.2 Reference list for sending apps (v3.5)
`GET /api/v1/integrations/reference` (same API-key authentication as the draft routes; a browser session does not open it) returns the key's own account's **categories with their subcategories and types**, and its **active payment methods**, so a sender can write its guesses in the account's own words:
```json
{"categories":[{"id":1,"name":"Dining","type":"EXPENSE","subcategories":[{"id":10,"name":"Order-in"}]}],
 "paymentMethods":[{"id":4,"type":"CREDIT_CARD","name":"HDFC Bank Credit Card ••1234","bankName":"HDFC Bank","last4":"1234","nickname":""}]}
```
Since v3.7 it also carries the account's keyword rules as `categoryRules` (§29). It is read only, sent with `Cache-Control: no-store`, and deliberately small: **no** colours, owner names, expiry dates, entries, amounts or participants, and nothing from another account. Inactive methods are left out, because a draft cannot use them. The ids are there for senders that want them, but a sender should send **names** (the server matches names case-insensitively and turns an unknown name into a hint): a name that disappears between fetching the list and sending becomes a harmless hint, while a stale id is a `400`. Limited by the same per-address API rate limit as the other routes.

## 28. Android SMS reader (v3.4)
A small native app in `android/` that reads bank and UPI text messages on a phone and sends each expense to the draft API. It is **only a sender**: no expense list, no reports, and no copy of your data; everything is reviewed in the web app's Drafts page. Sideloaded APK only (Google Play does not allow an app that reads SMS without being the default messaging app).
- **Layout:** `android/parser` is plain Kotlin with no Android classes, so its 47 unit tests run on any JVM (`make android-test`); `android/app` is the Android app (Kotlin, Jetpack Compose, minSdk 26, targetSdk 36) and depends on it. No Room, OkHttp or JSON library: a small SQLite helper, `HttpURLConnection` and a hand-written JSON writer keep it small (1.4 MB release APK).
- **What it reads:** new texts through a `SMS_RECEIVED` receiver (only the system may send to it) and, on request, the inbox for the last 1, 7, 30 or 90 days. Only senders that look like bank headers (`VM-HDFCBK`, `AX-ICICIB-S`) are read; texts from phone numbers are never read unless the sender is added in Settings, and they are not even listed. OTPs, promotions, bill reminders and statements, failed or declined payments, amounts in foreign currency and balance enquiries are skipped, with the reason shown. Money received is skipped unless switched on; ATM withdrawals likewise.
- **What it extracts:** amount (`Rs.`, `INR`, `₹`, Indian digit grouping, never a balance or limit), date (from the text, else the arrival day in the phone's time zone; a date more than 45 days away is not trusted), a description (the payee or merchant, tidied), the instrument (UPI, credit or debit card, net banking, wallet; a 12-digit reference number marks UPI), card last four digits, and a guess at the category and subcategory from an **editable** rule list written against the project's own category names (for example Swiggy is Dining, Order-in). A shop that fits several categories is left without a category so the reviewer chooses.
- **What it sends:** `POST /api/v1/integrations/drafts` with `source` (default `android-sms`), `date`, `amount`, `description`, `category`, `subcategory`, `paymentMethodType`, `paymentMethodLast4` and a stable `externalId`. **The text of the message never leaves the phone**, and neither do other messages or contacts.
- **No duplicates:** `externalId` is a hash of the sender and the text plus a position number, so two genuinely identical texts stay distinct. It deliberately leaves out the arrival time, because the system reports slightly different times to the live receiver and to the inbox reader (an id that included it turned every rescan into new drafts; found and fixed while testing). A permanent table of handled ids means a rescan never re-adds a message, and the server also refuses a repeated `externalId`.
- **Queue and retries:** every draft is written to a local SQLite queue first and sent by a WorkManager job that needs a network connection. A `5xx`, a timeout or no connection waits and retries, 30 seconds doubling to at most 6 hours (a server `Retry-After` wins); a `400` marks that one draft failed (no endless retry; *Retry failed* re-queues); `401`/`403` (key revoked) and `404`/`3xx` (wrong address) **stop all sending**, show a banner and a notification, and resume after the key or address is saved again. Redirects are never followed, so the key cannot be handed elsewhere.
- **Security and privacy:** the API key is held in Keystore-backed encrypted storage; backups and device transfer are switched off; the address must be `https://` (debug builds may also use plain `http://` to `10.0.2.2`, `localhost` or `127.0.0.1` for an emulator); no analytics or crash-reporting SDK; only one account's drafts can ever be created with a key. Release signing keys are not in the repository and not created by it.
- **Screens:** Home (server and last send, counts of sent, waiting, failed and skipped, the recent list with *Don't send* and *Ignore this sender*, scan buttons, a banner for missing permission or a stopped sender), Server & key (with *Test connection*, which sends a draft that the server is certain to refuse: a 400 proves the key works, a 401 that it does not), Category rules (one rule per line, `words > Category > Subcategory > Name`, `*` to look anywhere in the text), and Settings (the two switches, extra and blocked senders, clear history). A notification says how many drafts arrived and opens the Drafts page.
- **Android 13+ restriction:** a sideloaded app cannot be granted the SMS permission until *Allow restricted settings* is chosen in its App info page.
- **Tested:** 47 JVM unit tests (parser, rules text, back-off, server address, request body, status mapping), and a manual run on an emulator against a local backend: setup and connection test, live texts of every kind, inbox rescans (no duplicates), an outage (drafts wait, then arrive), a revoked key (stops, recovers after saving), and a shrunken release build restarting with its encrypted key intact. Not tested: a real phone, real bank texts, and other banks' wording than the synthetic samples.
- **Known limits:** the guesses are heuristics and will miss or mis-file some messages (the Drafts page is the safety net); the app cannot learn from your corrections because reviewed drafts are cleared; non-English texts are not handled.

### 28.1 Guessing only from the account's own lists (v3.6)
The app fetches the reference list (27.2) when the key is saved, when the app opens, before sending and before an inbox scan (at most every 6 hours, and a failed try is not repeated for 15 minutes), and on **Refresh now** in Settings. The list is kept **encrypted** on the phone next to the key (payment method names carry bank names and digits), is dropped when the server address or key changes, and is never sent anywhere. Without a list, for example against an older server (the route answers `404`) or before the first fetch, the app guesses from its built-in starting rules alone, as it did before this section. **With a list, a guess may only name something in it:** each draft is refined before it is queued, and whatever the rules or the text suggested that is not in the list, or fits more than one thing in it, is removed.
- **Category:** a payment is an expense or an investment, money received is income. (a) The rule's category is looked up by name, ignoring case, `&`/`and`, punctuation and Latin accents. (b) If the account has no such category but has the rule's subcategory in exactly one place, that category is used. (c) With no usable rule, the payee's name is searched for one of the account's subcategory names, then category names, as whole words (names of fewer than four letters are never searched for); when several fit, the longest name wins, and a tie is left unguessed. Rules only apply to text that named a payee.
- **Payment method:** by kind and card digits, then by bank. Card digits must agree; a card with no digits on record stands in only when no card has these digits and the bank agrees. Several candidates are told apart by the bank in the text; a method of another bank is never chosen just because it is the only one. Only the method's own name is sent; when none matches, the method, kind and digits are all left empty.
- **Nothing outside the list:** a category the rules named but the account lacks (and whose subcategory is not found in exactly one place) is dropped, and so is a subcategory the account lacks under that category, a payee that names nothing in the list, and an unmatched card. No hint is stored for them, so the review screen never shows words the account does not have. With an empty list nothing is guessed at all. What the text itself said (amount, date, payee as the description) is never removed. Only names are sent, never ids.
- **Rules come from the account:** the rules are no longer edited on the phone (see §29). They arrive in the same reference reply as the lists, in the order they are tried, and the rules screen only shows them (payments and money received separately) with a **Refresh from server** button. An account that has **no rules** gets an empty list, and the app then uses no rules at all: a payee is still matched against the account's subcategory and category names, but the app's built-in starting rules are not consulted. The built-in rules apply only before the first download and against an older server whose reply has no `categoryRules` field (where the screen says so). **Settings** shows how many categories, subcategories, methods and rules are loaded and when, with a refresh button.
- **Tested:** 84 JVM tests in all (matching and reading the list, reading the server's rules by direction, an older server with no rules field, an account with no rules guessing nothing from rules, and that nothing outside the list survives); on an emulator against a copy of a real account: a UPI payment at an HDFC account went to the HDFC UPI method and not the ICICI one, a card with known digits to that card, an HDFC card with unknown digits to the one HDFC card with none on record, and a payee only a subcategory name described ("Live Events Arena") to Entertainment, Live events; a revoked key gave "The server refused the key." and kept the loaded list.

## 29. Category rules on the server (v3.7)
The keyword rules that guess a category from a payee are the account's own data, kept on the server and edited on the website, and the Android app downloads them with the category lists.
- **Table `category_rules`** (migration 008): `id`, `account_id`, `position` (the order rules are tried, the first match wins), `keywords TEXT[]` (1–20 words of at most 60 characters), `category_id`, `subcategory_id` (optional), `merchant` (the clean name to show, at most 100 characters), `anywhere` (also look in the rest of the message, not only the payee) and timestamps. Rules point at real categories and subcategories by id, with the same cross-account guard as the other tables (composite foreign keys), so a rule can never name another account's category. **Deleting a category deletes its rules; deleting a subcategory widens the rules that used it to the whole category.** There is no direction column: a rule for an income category applies to money received, any other rule to money spent. An account may have at most **200** rules (409 beyond that).
- **API** (any participant of the account; an administrator needs an account chosen): `GET/POST /api/v1/category-rules`, `GET/PUT/DELETE /api/v1/category-rules/{id}`, and `POST /api/v1/category-rules/reorder` with `{"ids":[…]}`, which must list **every** rule of the account exactly once (a stale or incomplete list is refused with 409 and changes nothing) and returns the list in the new order. A rule is `{id, position, keywords, categoryId, categoryName, categoryType, subcategoryId|null, subcategoryName, merchant, anywhere, direction}` with `direction` `SPENT` or `RECEIVED`. Words are trimmed and squeezed, empty ones dropped and repeats removed ignoring case; a missing or foreign category or a subcategory of another category is a 400 on `categoryId` or `subcategoryId`. A new rule goes to the end.
- **Reference route (27.2):** the reply gains `"categoryRules":[{"keywords":[…],"category":"Food & Dining","subcategory":"Order-in","merchant":"","anywhere":false,"direction":"SPENT"}]`, in the order they are tried, with **names** (as for the lists), empty strings for no subcategory or name, and an empty array for an account with no rules. An older sender that ignores the field is unaffected.
- **Web page `/category-rules`** (nav link *Rules*): the rules in order, numbered, each showing its words, where it files the payment, the name it shows and whether it also looks in the rest of the text; a form to add a rule (words separated by commas, a category, a subcategory from that category, a name to show, an "also look in the rest of the message" box), Edit in place, Delete after confirmation, and up and down buttons that send the whole new order (and reload if the rules changed elsewhere meanwhile). Without categories the page points to the Categories page first.
- **Starting state:** an account has **no rules** after the migration, including the Default account and production, so the app guesses there only from subcategory and category names until rules are added. The local demo account (id 2) gets 36 rules from `scripts/seed-demo-rules.sql` (`make seed-demo-rules`, also run by `make seed-demo`).
- **Tested:** unit tests for the service rules, the handlers and the reference reply; integration tests for CRUD, validation, ordering and reorder, direction by category type, account isolation, deletion of a category or subcategory, the 200-rule limit and the reference route; 13 UI tests for the page; and the reference route was checked on a scratch copy of the demo account (36 rules, in order, credit rules marked `RECEIVED`).

## 30. A participant on an API key (v3.8)
A key can name the participant its drafts are **paid by**, so an app that sends drafts for one person (their phone's SMS reader) does not have to say who paid.
- **Column:** `api_keys.participant_id` (migration 009), optional, with a composite foreign key `(participant_id, account_id)` to `participants`, so a key can only name a participant of its own account. Existing keys have none.
- **Creating a key:** `POST /api/v1/api-keys` accepts `participantId` (a participant of the account; absent or `null` for none). An id that is zero, negative, unknown or belongs to another account is a 400 on `participantId`, and nothing is stored. The key list and the create reply carry `participantId` (or `null`) and `participantName` (`""` for none). A key's participant is chosen when it is created; to change it, revoke the key and create another.
- **Effect on drafts:** when a draft arrives through a key with a participant and the sender names **no** payer (neither `paidById` nor `paidBy`), the draft is paid by the key's participant, and approving it keeps that payer. A payer the sender names always wins, by id or by name; a name that matches nobody stays a hint and is **not** replaced by the key's participant. A key with no participant behaves as before.
- **Removing participants:** a participant who is a key's payer cannot be deleted (409, the message now also mentions API keys) until that key is revoked, so a key never silently starts sending drafts with no payer.
- **UI:** the API keys page has a **Paid by** dropdown ("Nobody (decided at review)" by default, then the account's participants) next to the key name, and each listed key says who its drafts are paid by or that there is no payer.
- **Tested:** unit tests for the service (participant stored, refused when unknown or not positive, none allowed) and handler (carried in the request and reply, used as the default payer, a named payer winning, a key with none leaving the payer alone); integration tests against Postgres for all of that plus another account's participant being refused and the delete block lifting once the key is revoked; four UI tests for the dropdown and the list.


## 31. Spend over time by category and subcategory (v3.9)
The Analytics page gains a **Spend over time** section: one chart per category, with the category's subcategories stacked inside it, at **daily, weekly or monthly** level.
- **API:** `GET /api/v1/analytics/series?granularity=day|week|month` plus the same filters as the list (type, category, subcategory, dates, payment method, payer). `granularity` defaults to `day`; any other value is a 400 on `granularity`. Like the other breakdowns it covers one category type, the type filter if set, else `EXPENSE`, and the reply names it in `breakdownType`.
- **Periods:** a period is named by its first day: the day itself, the **Monday** of an ISO week, or the first of a month (`2026-12-28` for the week of 28 Dec). The axis is dense: every period between the start and end of the range appears, with zero where nothing was spent. The range is the date filter when given, otherwise the first to the last period that has entries. At most **92 days, 104 weeks or 36 months** are returned, the most recent ones; when the range was longer the reply has `truncated: true` and the totals cover only the periods shown.
- **Reply:** `{ breakdownType, granularity, periods: [...], truncated, categories: [{ id, name, color, total, series: [...], subcategories: [{ id, name, total, series: [...] }] }] }`. Each `series` lines up with `periods` and holds rupees. Categories and subcategories are ordered by total, largest first, and only those with spend in the shown periods appear.
- **UI:** a section under the existing charts with a Daily / Weekly / Monthly switch (Daily by default, since the default filter is the current month). Each category is a card with its total, a stacked bar chart of its subcategories over the periods, a legend of subcategory totals, and hover text per bar. A category with several subcategories stacks them as shades of its own colour (darkest for the largest) and lists each with its total under the chart; a category with one subcategory is a single block. A note appears when the range was truncated. The section follows the page's filters, and the switch is kept in the URL (`granularity`, left out for the default Daily), so it survives a reload and travels with the filters between the Expenses and Analytics links.
- **Tested:** unit tests for the period maths (Monday weeks, month ends, dense axis, truncation, ordering, type default), handler tests for the route and validation, integration tests against Postgres for each granularity, filters, account isolation and the empty case, and UI tests for the section.
