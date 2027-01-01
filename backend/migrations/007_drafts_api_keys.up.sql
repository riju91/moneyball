-- Draft expenses and the API keys other apps use to create them.
-- Requires PostgreSQL 15 or newer (ON DELETE SET NULL with a column list).

-- ---- API keys ----
-- A key belongs to one account and can only create and read drafts in it. Only the SHA-256
-- hash of the key is stored, so a database leak cannot be replayed; the key itself is shown
-- once, when it is created. Revoking keeps the row, so the list still shows what existed.
CREATE TABLE api_keys (
    id           BIGSERIAL PRIMARY KEY,
    account_id   BIGINT NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    name         TEXT NOT NULL CHECK (length(btrim(name)) > 0 AND length(name) <= 100),
    prefix       TEXT NOT NULL,               -- the first characters, to recognise a key in the list
    key_hash     TEXT NOT NULL UNIQUE,
    created_by   TEXT NOT NULL,               -- email of the administrator who created it
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_used_at TIMESTAMPTZ NULL,
    revoked_at   TIMESTAMPTZ NULL,
    CONSTRAINT uq_api_keys_id_account UNIQUE (id, account_id)
);
CREATE INDEX idx_api_keys_account ON api_keys (account_id);

-- ---- draft expenses ----
-- What an outside app found (a bank message, a receipt...), waiting for a person to review it.
-- Only the date and amount are required: category, subcategory, payment method and payer can
-- be filled in during review. Names the other app sent that did not match anything are kept
-- as hints (hint_*) for the reviewer.
--
-- A reviewed draft stays as a small tombstone (status APPROVED or DISCARDED, with its links
-- and text cleared): the (source, external_id) pair stays taken, so an app that retries a
-- request cannot bring back a draft somebody already dealt with.
CREATE TABLE draft_expenses (
    id                  BIGSERIAL PRIMARY KEY,
    account_id          BIGINT NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    expense_date        DATE NOT NULL,
    amount_paise        BIGINT NOT NULL CHECK (amount_paise > 0),
    category_id         BIGINT NULL,
    subcategory_id      BIGINT NULL,
    payment_method_id   BIGINT NULL,
    paid_by_id          BIGINT NULL,
    description         TEXT NOT NULL DEFAULT '',
    source              TEXT NOT NULL DEFAULT '' CHECK (length(source) <= 64),
    external_id         TEXT NULL CHECK (external_id IS NULL OR (length(external_id) BETWEEN 1 AND 200)),
    hint_category       TEXT NOT NULL DEFAULT '',
    hint_subcategory    TEXT NOT NULL DEFAULT '',
    hint_payment_method TEXT NOT NULL DEFAULT '',
    hint_paid_by        TEXT NOT NULL DEFAULT '',
    status              TEXT NOT NULL DEFAULT 'PENDING' CHECK (status IN ('PENDING', 'APPROVED', 'DISCARDED')),
    expense_id          BIGINT NULL REFERENCES expenses(id) ON DELETE SET NULL,
    api_key_id          BIGINT NULL,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
    reviewed_at         TIMESTAMPTZ NULL,
    CONSTRAINT chk_draft_subcategory_needs_category CHECK (subcategory_id IS NULL OR category_id IS NOT NULL),
    -- every link stays inside the draft's own account
    CONSTRAINT fk_draft_category_account       FOREIGN KEY (category_id, account_id)       REFERENCES categories (id, account_id)      ON DELETE SET NULL (category_id),
    CONSTRAINT fk_draft_subcategory_category   FOREIGN KEY (subcategory_id, category_id)   REFERENCES subcategories (id, category_id) ON DELETE SET NULL (subcategory_id),
    CONSTRAINT fk_draft_payment_method_account FOREIGN KEY (payment_method_id, account_id) REFERENCES payment_methods (id, account_id) ON DELETE SET NULL (payment_method_id),
    CONSTRAINT fk_draft_paid_by_account        FOREIGN KEY (paid_by_id, account_id)        REFERENCES participants (id, account_id)    ON DELETE SET NULL (paid_by_id),
    CONSTRAINT fk_draft_api_key_account        FOREIGN KEY (api_key_id, account_id)        REFERENCES api_keys (id, account_id)        ON DELETE SET NULL (api_key_id)
);
CREATE INDEX idx_drafts_account_status_date ON draft_expenses (account_id, status, expense_date DESC, id DESC);
-- one draft per (source, external id) in an account: this is what makes creating them repeatable
CREATE UNIQUE INDEX uq_drafts_external ON draft_expenses (account_id, source, external_id) WHERE external_id IS NOT NULL;
