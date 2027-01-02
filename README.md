# Moneyball – personal expense tracker

Demo Video: https://youtu.be/h_ach8X00IU

Go + PostgreSQL backend, React (Vite + TypeScript) UI. See [docs/SPEC.md](docs/SPEC.md).

```
backend/   Go API (config/, migrations/, internal/, integration/)
ui/        React app
deploy/k8s Kubernetes manifests
```

## Contents

- [Run locally](#run-locally) (Makefile commands)
- [Production guide: Aiven + Google + Render](#production-guide-aiven-postgres--google-sign-in--render) (step by step, with every environment variable explained)
- [Configuration](#configuration), [Tests](#tests), [API](#api-prefix-apiv1)
- [Accounts and Google sign-in](#accounts-and-google-sign-in), [Rate limiting](#rate-limiting)
- [Draft expenses API for other apps](#draft-expenses-api-for-other-apps)
- [Android SMS reader app](#android-sms-reader-app)

## Run locally

**You need:** Go 1.25 or newer, Node 22 or newer, PostgreSQL 16 (a local install or Docker), and `make`. On macOS with Homebrew the Makefile finds Go, Node and PostgreSQL itself.

**Steps**
1. **Database.** Either use a local PostgreSQL install, or Docker:
   ```bash
   make db-local   # local install: creates role "moneyball" and databases "moneyball" and "moneyball_test" (set PSQL=/path/to/psql if psql is not on PATH)
   make db-up      # or: PostgreSQL in Docker through docker-compose (make db-down stops it)
   ```
2. **Start everything.**
   ```bash
   make dev
   ```
   This starts a fake Google sign-in, the API and the UI together. Open http://localhost:5173, click *Continue with Google*, type any email on the fake sign-in page and click *Sign in*. Ctrl-C stops all three. The API applies the database migrations itself on start.
3. **Become an administrator.** Locally the administrator email is `admin@example.com`. To use your own, put `ADMIN_EMAIL=you@example.com` in a file called `.env.local` in the repo root (gitignored), or run `make dev ADMIN_EMAIL=you@example.com`.
4. **Let a person sign in.** Only administrators and participants can sign in. As an administrator open the account, go to *Participants*, and set each participant's email. Then sign in with that email on the fake sign-in page to see their view.

**Makefile commands** (`make help` prints this list)

| Command | What it does |
|---|---|
| `make dev` | fake Google + API + UI together, Ctrl-C stops all |
| `make dev-google` | the same but with **real** Google sign-in (see [Real Google sign-in locally](#real-google-sign-in-locally)) |
| `make run-idp` / `make run-backend` / `make run-ui` | run just one piece (the fake Google, the API with the local config, or the UI dev server) |
| `make psql` | open `psql` on the local dev database |
| `make seed-demo` | fill a demo account (`ACCOUNT_ID=2` by default) of the **local** database with 12 months of sample income, expenses and investments so the charts have something to show. It refuses to touch an account that already has data unless you add `RESET=1`, which replaces that account's entries, payment methods and categories. Never run it against production. |
| `make seed-demo-rules` | give a demo account (`ACCOUNT_ID=2`) of the **local** database its category rules (`make seed-demo` already runs it) |
| `make db-local` / `make db-up` / `make db-down` | create the local databases / start / stop PostgreSQL in Docker |
| `make test`, `make test-unit`, `make test-integration`, `make test-ui` | all tests, or one suite (integration tests need PostgreSQL and the `moneyball_test` database) |
| `make build` | build the API binary and the UI |
| `make docker` / `make docker-single` | separate backend and UI images / the single image Render and Fly.io build |

**Settings:** the ports are `BACKEND_PORT` (8080), `UI_PORT` (5173) and `IDP_PORT` (9099), and `make dev` stops with a message if one is busy. Pick another with e.g. `make dev BACKEND_PORT=18080`. Keep the UI on 5173 when you use real Google sign-in, because the redirect address is fixed to that port. Personal settings (`ADMIN_EMAIL`, `GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`) go in `.env.local`, never in git.

## Production guide: Aiven Postgres + Google sign-in + Render

Do the three parts in this order: the database first (Part 1), then the Google client (Part 2, which needs your Render web address), then Render itself (Part 3). Part 4 is the first sign-in.

### Part 1. PostgreSQL on Aiven

1. Create an account at https://aiven.io and choose *Create service* → **PostgreSQL**. Pick a cloud, a region close to your Render region (for speed), and a plan (the free plan is enough for one household).
2. Wait until the service shows *Running*. On its *Overview* page, copy these values, which map onto Render environment variables:

   | Aiven shows | Render variable |
   |---|---|
   | Host | `MONEYBALL_DATABASE_HOST` |
   | Port (not 5432, for example 26978) | `MONEYBALL_DATABASE_PORT` |
   | User (default `avnadmin`) | `MONEYBALL_DATABASE_USER` |
   | Password | `MONEYBALL_DATABASE_PASSWORD` |
   | Database name (default `defaultdb`) | `MONEYBALL_DATABASE_NAME` |

   The connection needs TLS: `MONEYBALL_DATABASE_SSLMODE=require`, which `render.yaml` already sets.
3. **Network access.** In the service's *Allowed IP addresses* (or *Network access*), make sure Render can reach it. Render's free instances have changing outbound addresses, so the list may have to stay open (`0.0.0.0/0`). The connection is still protected by TLS and the password, so keep that password strong and private. On a paid Render plan with fixed addresses you can restrict the list to them.
4. **Tables.** You do not create any. The app applies its migrations on every start, so the first deploy creates all tables (empty, with no categories or participants).
5. **Backups:** keep Aiven's backups on. Deleting an account in the app is permanent.
6. To look inside the database from your computer, use the *Connection information* and `psql "postgres://USER:PASSWORD@HOST:PORT/defaultdb?sslmode=require"`. Never commit that address or password.

### Part 2. Google sign-in

There are no passwords in this app: people sign in with Google, and only an administrator's or a participant's email is let in.

1. Open https://console.cloud.google.com and create a project (for example "Moneyball").
2. **APIs & Services → OAuth consent screen** (or *Google Auth Platform*). Choose *External*, give it an app name and your email, and save. The scopes needed are `openid`, `email` and `profile`, which are the defaults.
3. **Publishing status.** While the app is in *Testing*, only the Google addresses you list under *Test users* can sign in. Add every person who will use it (the administrators and all participants). Alternatively, choose *Publish app*. Because only basic scopes are used, Google does not need to review it.
4. **Credentials → Create credentials → OAuth client ID**, type **Web application**. Under *Authorized redirect URIs* add exactly:
   - `https://YOUR-APP.onrender.com/api/v1/auth/google/callback` (your real Render address, with `https` and no trailing slash)
   - `http://localhost:5173/api/v1/auth/google/callback` (only if you also want real Google sign-in locally)
5. Copy the **Client ID** and **Client secret**. They go into Render as environment variables (Part 3) and never into git.
6. If you do not know your Render address yet, create the Render service first (Part 3), read its `onrender.com` address from the dashboard, then come back and add the redirect URI. You can also choose the service name in `render.yaml` yourself (`moneyball` gives `moneyball.onrender.com`, unless that name is taken).

### Part 3. Deploy on Render

1. Push this repository to GitHub.
2. In the Render dashboard choose **New → Blueprint** and select the repository. Render reads `render.yaml`, which defines one Docker web service (the API serves the built UI itself, so there is one service and one address) and asks you for every value marked `sync: false`.
3. Fill in the environment variables:

   | Variable | Value and meaning |
   |---|---|
   | `MONEYBALL_DATABASE_HOST`, `_PORT`, `_USER`, `_PASSWORD`, `_NAME` | from Aiven (Part 1) |
   | `MONEYBALL_DATABASE_SSLMODE` | `require`, already set in `render.yaml`. Aiven refuses unencrypted connections. |
   | `MONEYBALL_AUTH_GOOGLE_CLIENTID` | the Client ID from Google (Part 2). Without the three Google values nobody can sign in. |
   | `MONEYBALL_AUTH_GOOGLE_CLIENTSECRET` | the Client secret from Google |
   | `MONEYBALL_AUTH_GOOGLE_REDIRECTURL` | `https://YOUR-APP.onrender.com/api/v1/auth/google/callback`. It must match the redirect URI in Google character for character. |
   | `MONEYBALL_AUTH_ADMINEMAILS` | comma-separated Google emails of the administrators, for example `me@gmail.com,other@gmail.com`. Administrators create accounts and add participants. |
   | `MONEYBALL_SERVER_TRUSTEDPROXYHOPS` | `1`, already set in `render.yaml`. Render has one proxy in front of the app. It lets the rate limits tell visitors apart, and forged `X-Forwarded-For` values cannot dodge them. See [Rate limiting](#rate-limiting). |
   | `MONEYBALL_AUTH_SESSIONTTL` | optional. How long a sign-in lasts. The default is `168h` (7 days). |
   | `MONEYBALL_AUTH_COOKIESECURE` | optional. The default `true` is right for https. Only set `false` for plain-http local work. |
   | `MONEYBALL_SERVER_RATELIMIT_AUTHPERMINUTE`, `_APIPERMINUTE`, `_EXPORTPERMINUTE` | optional. Request limits per visitor. Defaults 10, 300 and 10. A negative value turns one off. |
   | `MONEYBALL_LOG_LEVEL` | optional: `debug`, `info` (default), `warn` or `error` |
   | `PORT` | set by Render. The server listens on it automatically. |

   `MONEYBALL_AUTH_USERNAME` and `MONEYBALL_AUTH_PASSWORD` from older versions are ignored (HTTP basic auth was replaced by Google sign-in), and the server logs a warning if they are still set.
4. Click **Apply**. Render builds the Docker image and starts it. In the service's *Logs* you should see the migrations run and the server listening. The health check is `/readyz`, which answers only when the database is reachable.
5. **Free plan:** the service sleeps when idle, and the first request after a pause can take up to a minute. Change `plan: free` to `starter` in `render.yaml` to keep it awake. With `autoDeploy: true` every push to `main` redeploys.
6. Changing a variable later: Render → the service → *Environment*, edit, and it redeploys. `render.yaml` only supplies values when the Blueprint is first created, so later changes to that file do not update an existing service's variables.

### Part 4. First sign-in and checks

1. Open `https://YOUR-APP.onrender.com` and click *Continue with Google*. Sign in with an address listed in `MONEYBALL_AUTH_ADMINEMAILS`.
2. As an administrator you land on *Accounts*. Create an account (or open an existing one), add its categories and payment methods, and on *Participants* add each person with their Google email. They can sign in as soon as their email is saved.
3. Quick checks from a terminal:
   ```bash
   curl -i https://YOUR-APP.onrender.com/healthz    # 200 = the server is up
   curl -i https://YOUR-APP.onrender.com/readyz     # 200 = the database is reachable; 503 = check the Aiven values and network access
   curl -s -o /dev/null -w "%{http_code}\n" https://YOUR-APP.onrender.com/api/v1/categories   # 401 when not signed in
   ```

**If something fails**

| Symptom | Likely cause |
|---|---|
| Google shows `redirect_uri_mismatch` | the redirect URI in Google and `MONEYBALL_AUTH_GOOGLE_REDIRECTURL` differ (check `https`, the host and the path) |
| Google says "access blocked" or "access denied" | the app is in *Testing* and that address is not a test user |
| "This Google account has not been added to Moneyball" | the email is not an administrator email or a participant's email. Fix it in Render or on the *Participants* page. |
| "Google sign-in has not been set up on this server" | one of the three Google variables is missing |
| `/readyz` returns 503, or the logs show a database error | wrong host, port, user, password or database name, or Aiven's network access is blocking Render |
| The page loads but sign-in loops back | usually a wrong client secret; check the service logs |
| 429 "too many requests" for everyone at once | visitors share one rate-limit bucket: check `MONEYBALL_SERVER_TRUSTEDPROXYHOPS` |

**Security notes:** turn on two-step verification for Google, GitHub, Render and Aiven. Whoever controls the Render variables controls who is an administrator. If a database password was ever shared anywhere, rotate it in Aiven and update `MONEYBALL_DATABASE_PASSWORD` in Render.

Fly.io and Kubernetes are covered further down.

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
`GET/POST /category-rules`, `GET/PUT/DELETE /category-rules/{id}` and `POST /category-rules/reorder` (the account's keyword rules for guessing a category, in the order they are tried; the reference route for sending apps carries them too).
`GET /drafts`, `GET/PUT/DELETE /drafts/{id}`, `POST /drafts/{id}/approve` (review drafts sent by other apps), `GET/POST/DELETE /api-keys` (administrators), and `POST /integrations/drafts` plus `GET /integrations/reference` for the sending app, see [Draft expenses API](#draft-expenses-api-for-other-apps).
Required expense fields: `date`, `amount` (rupees), `categoryId`, `subcategoryId`; `paymentMethodId`, `paidById` (a participant) and `description` are optional.

## Deploy (Kubernetes)

`make docker`, push the images to your registry, edit the placeholders in `deploy/k8s/moneyball.yaml` (DB host, secret, ingress host, image names) and `kubectl apply -f` it.

**Export:** the *Export CSV* button on the Expenses page downloads every entry matching the current filters (`GET /api/v1/expenses/export`, spec section 24).

The **Analytics** page (`/analytics`) shows the savings totals and charts for the same filters as the Expenses page; filters follow you between the two (spec section 22). Its data comes from `GET /api/v1/analytics`. Below the charts, **Spending over time** shows one chart per category, with its subcategories stacked inside, at daily, weekly or monthly level (a Daily / Weekly / Monthly switch, Daily by default); it comes from `GET /api/v1/analytics/series?granularity=day|week|month` with the same filters (spec section 31).

The UI is responsive: on phones the expense list becomes cards, the filters collapse and the nav scrolls sideways (see spec §20).

## Deploy on Render or Fly.io (single container)

For Render, follow the [step-by-step production guide](#production-guide-aiven-postgres--google-sign-in--render) above. This section is the short reference, plus Fly.io.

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
Sign in with `admin@example.com` (the placeholder administrator in `config.local.yaml`; override with `ADMIN_EMAIL=...` in `.env.local`) or with the email of a participant. The fake provider is not part of the server binary or the Docker image.

### Real Google sign-in locally

1. In Google Cloud Console, open your OAuth client (Credentials → your *Web application* client, or create one as above) and add the authorized redirect URI `http://localhost:5173/api/v1/auth/google/callback`. While the consent screen is in *Testing*, add your Google address under *Test users*.
2. Put the client in `.env.local` in the repo root (gitignored, never commit it):
   ```
   GOOGLE_CLIENT_ID=...apps.googleusercontent.com
   GOOGLE_CLIENT_SECRET=...
   ADMIN_EMAIL=you@gmail.com
   ```
3. `make dev-google`, open http://localhost:5173 and click *Continue with Google*. This is `make dev` without the fake provider. Only addresses that are an administrator or a participant's email can sign in.

## Rate limiting

Per client address, in memory (each server instance counts on its own), answered with `429` and a `Retry-After` header:

| Setting | Default | Covers |
|---|---|---|
| `MONEYBALL_SERVER_RATELIMIT_AUTHPERMINUTE` | 10 | the two sign-in endpoints that call Google |
| `MONEYBALL_SERVER_RATELIMIT_APIPERMINUTE` | 300 | every API request (a page load is about 6) |
| `MONEYBALL_SERVER_RATELIMIT_EXPORTPERMINUTE` | 10 | CSV export |

Each limit allows a short burst (a third of the per-minute rate, at least 5). A negative value turns that limit off. `/healthz`, `/readyz` and the app files are never limited.

**Which address counts as "the client"** matters: behind a hosting proxy the TCP peer is the proxy itself, and `X-Forwarded-For` is only trustworthy for the entries the platform wrote. So the server never believes that header on its own:
- `MONEYBALL_SERVER_TRUSTEDPROXYHOPS=N`: the number of proxies in front of the app. The address N entries from the right of `X-Forwarded-For` is used. It is set to `1` in `render.yaml`. `0` (the default) ignores the header.
- `MONEYBALL_SERVER_CLIENTIPHEADER=Fly-Client-IP`: a header the platform overwrites with the real client address. It is set in `fly.toml` and wins over the hops setting. Only use it where the platform really overwrites the header.
- If neither is set on Render or Fly.io, the server logs a warning at start-up, and all visitors then share one bucket.

**Checking it on Render** (its forwarding layout is not documented, so verify): open the site from two different networks, for example your laptop and your phone on mobile data. Use up one network's allowance by reloading the sign-in page about 15 times until it answers 429. The other network must still load normally. If both are refused together, visitors share a bucket: raise the limits or change the hops setting.

## Draft expenses API for other apps

Another app can send expenses it found (an SMS reader, a bank feed) as **drafts**. People review them on the **Drafts** page, fix anything missing, then add them to the expenses or discard them. Nothing counts as an expense until it is approved. Details are in spec section 27.

1. **Create a key.** Sign in as an administrator, open the account, go to **API keys** and create a key named after the app. Pick a **Paid by** participant if the app sends one person's expenses (for example their phone): drafts it sends without a payer are then paid by that person. Copy it straight away: it is shown once and only its hash is stored. A key belongs to one account and can only create drafts and read back the drafts it created.
2. **Send a draft** (only `date` and `amount` are required):
   ```bash
   curl -X POST https://YOUR-APP.onrender.com/api/v1/integrations/drafts \
     -H "Authorization: Bearer mb_YOUR_KEY" -H "Content-Type: application/json" \
     -d '{"date":"2027-01-05","amount":450.50,"category":"Food","subcategory":"Groceries",
          "paymentMethod":"UPI","paidBy":"Riju","description":"Weekly shop","externalId":"sms-123"}'
   ```
   Categories, subcategories, payment methods and payers can be given as ids (`categoryId`, …) or as names (matched ignoring case, within that account). A name that matches nothing is not an error: it is kept as a hint and shown at review.
   A payment method can also be named by kind: `"paymentMethodType":"CREDIT_CARD","paymentMethodLast4":"1234"` picks the one active method of that type (and digits). `paymentMethodType` is one of `UPI`, `CASH`, `NET_BANKING`, `CREDIT_CARD`, `DEBIT_CARD`, `WALLET`, `OTHER`; an unknown type or digits that are not four digits are a `400`.
3. **Retry safely.** Give every item a stable `externalId`. Sending the same one again returns `200` with `"duplicate": true` (and the draft's current `status`) instead of creating another, and a draft that was approved or discarded never comes back.
4. **Ask what names to use:** `GET /api/v1/integrations/reference` (same `Authorization: Bearer` key) returns the account's categories with their subcategories and types, and its active payment methods (`id`, `type`, display `name`, `bankName`, `last4`, `nickname`). A sender can use it to guess in the account's own words, and should send **names** from it rather than ids: a name that has since gone is kept as a hint, while a stale id is refused. It also carries the account's keyword rules (`categoryRules`, in the order they are tried). Nothing else about the account is in it (no amounts, entries, owners or expiry dates).
5. **Check on it:** `GET /api/v1/integrations/drafts/{id}` returns the draft with `status` (`PENDING`, `APPROVED`, `DISCARDED`) and, once approved, the `expenseId`.
6. **Revoke** a key on the same page if it leaks; it stops working at once and is deleted, so it no longer appears in the list. Drafts it already sent stay.

Errors use the usual `{"error": {"code", "message"}}` body: `400` invalid data, `401` missing or revoked key, `409` too many pending drafts, `429` rate limited. Needs PostgreSQL 15 or newer (Aiven and the bundled `docker-compose.yml` are fine).

## Android SMS reader app

`android/` holds a small app that reads bank and UPI texts on your phone and sends each expense to the draft API above, so you only review and approve on the **Drafts** page. It only sends: it has no expense list and keeps no copy of your data. The text of a message never leaves the phone, only the amount, date, merchant, a guessed category and the payment method. Details are in spec section 28.

**Build it** (needs JDK 17 and the Android SDK with platform 36, for example from Android Studio, or `brew install openjdk@17 gradle` and `brew install --cask android-commandlinetools`):
```bash
make android-test      # the parser's 47 unit tests, on any JVM
make android-apk       # debug APK: android/app/build/outputs/apk/debug/app-debug.apk
make android-release   # UNSIGNED release APK; sign it yourself (keys are not in this repo)
```
Set `ANDROID_HOME` to your SDK if it is not the Homebrew location, or put `sdk.dir=…` in `android/local.properties` (gitignored).

**Install on your phone:** copy the APK over and open it, allowing installs from that source. Google Play does not accept an app that reads SMS, so this is sideload only.

**Set up:**
1. In the web app, as an administrator, open the account and create a key on **API keys** (name it, for example, "my phone"). Copy it.
2. Open the app, **Server & key**: enter your site address (`https://…`, it must be HTTPS) and the key. **Test connection** should say "Connected". Save.
3. Allow SMS access on the Home screen. On Android 13 and later, if it says the setting is restricted, open the app's info page, tap the ⋮ menu, choose **Allow restricted settings**, then try again.
4. Optional: tap **Last 1 day**, **Last 7 days**, **Last 30 days** or **Last 90 days** to turn texts already on the phone into drafts. Running it again never creates duplicates.

**What you will see:** each bank text becomes a draft within seconds (a notification says so and opens the Drafts page). The Home screen lists what was sent, what is waiting, and what was skipped and why (an OTP, a promotion, a credit, a failed payment). If the server is unreachable, drafts wait and are retried; if the key is revoked, sending stops with a banner until you enter a new key.

**Your own category and payment method names:** when the key is saved, and again whenever the app opens (at most every 6 hours), it fetches your account's categories and payment methods from `/api/v1/integrations/reference`. Guesses are then written in your own names: a rule that says `Dining` finds your "Food & Dining", a payee named like one of your subcategories is filed there, and a card or UPI text is matched to your own method by kind, card digits and bank. The lists are stored encrypted on the phone and are never sent anywhere; **Settings** shows what is loaded and has **Refresh now**. A guess only ever names something in those lists: a category, subcategory or payment method that is not in your account is left empty for you to pick, not sent as a hint. Against an older server that lacks the route, the app still works and guesses from its built-in rules alone.

**Category rules live on the website.** The keyword rules ("swiggy, zomato → Food & Dining › Food Delivery") belong to your account: add, edit, delete and reorder them on the **Rules** page (`/category-rules`), where each rule is a category and subcategory picked from your own lists. The app downloads them together with your lists, in the order they are tried (the first match wins), so a change made on the website reaches the phone at its next refresh (**Category rules → Refresh from server**, or **Settings → Refresh now**). The app's own **Category rules** screen only shows them. An account with no rules gets no rule-based guesses; the app still matches the payee against your subcategory and category names. A new account starts with no rules, so add some on the Rules page. **Settings** has switches for money received and ATM withdrawals (both off by default), and lists of extra or blocked senders.

**Reloading the app on the emulator after a change:** `make android-run` rebuilds the debug app, starts the emulator if none is running (`ANDROID_AVD=moneyball_test` by default; `make android-emulator` starts it alone), reinstalls the app keeping its saved server and key, grants the SMS and notification permissions and opens it. `make android-stop` closes the emulator.

**Trying it on an emulator** with a local backend: `adb emu sms send VM-HDFCBK "Sent Rs.450.00 From HDFC Bank A/C *1234 To SWIGGY On 01/01/27 Ref 123456789012"`, and use `http://10.0.2.2:<backend port>` as the server address (plain http is allowed only in debug builds, and only for that address, `localhost` and `127.0.0.1`).

## Production database config (local only)

Production credentials live in `backend/config/config.secret.yaml`, which is gitignored and must never be committed. Run the API against it with `go run ./cmd/server --config config/config.secret.yaml` (from `backend/`).

