-- Accounts: every piece of data belongs to exactly one account, and people (participants)
-- only ever see the account they belong to.

CREATE TABLE accounts (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL CHECK (length(btrim(name)) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_accounts_name ON accounts (lower(name));

-- All data that exists today moves into one default account.
INSERT INTO accounts (name) VALUES ('Default');

-- ---- account_id on every table (backfilled, then NOT NULL) ----
ALTER TABLE categories         ADD COLUMN account_id BIGINT REFERENCES accounts(id) ON DELETE RESTRICT;
ALTER TABLE subcategories      ADD COLUMN account_id BIGINT REFERENCES accounts(id) ON DELETE RESTRICT;
ALTER TABLE participants       ADD COLUMN account_id BIGINT REFERENCES accounts(id) ON DELETE RESTRICT;
ALTER TABLE payment_methods    ADD COLUMN account_id BIGINT REFERENCES accounts(id) ON DELETE RESTRICT;
ALTER TABLE recurring_expenses ADD COLUMN account_id BIGINT REFERENCES accounts(id) ON DELETE RESTRICT;
ALTER TABLE expenses           ADD COLUMN account_id BIGINT REFERENCES accounts(id) ON DELETE RESTRICT;

UPDATE categories         SET account_id = (SELECT id FROM accounts ORDER BY id LIMIT 1);
UPDATE subcategories      SET account_id = (SELECT id FROM accounts ORDER BY id LIMIT 1);
UPDATE participants       SET account_id = (SELECT id FROM accounts ORDER BY id LIMIT 1);
UPDATE payment_methods    SET account_id = (SELECT id FROM accounts ORDER BY id LIMIT 1);
UPDATE recurring_expenses SET account_id = (SELECT id FROM accounts ORDER BY id LIMIT 1);
UPDATE expenses           SET account_id = (SELECT id FROM accounts ORDER BY id LIMIT 1);

ALTER TABLE categories         ALTER COLUMN account_id SET NOT NULL;
ALTER TABLE subcategories      ALTER COLUMN account_id SET NOT NULL;
ALTER TABLE participants       ALTER COLUMN account_id SET NOT NULL;
ALTER TABLE payment_methods    ALTER COLUMN account_id SET NOT NULL;
ALTER TABLE recurring_expenses ALTER COLUMN account_id SET NOT NULL;
ALTER TABLE expenses           ALTER COLUMN account_id SET NOT NULL;

CREATE INDEX idx_categories_account         ON categories (account_id);
CREATE INDEX idx_subcategories_account      ON subcategories (account_id);
CREATE INDEX idx_participants_account       ON participants (account_id);
CREATE INDEX idx_payment_methods_account    ON payment_methods (account_id);
CREATE INDEX idx_recurring_expenses_account ON recurring_expenses (account_id);
CREATE INDEX idx_expenses_account_date      ON expenses (account_id, expense_date);

-- ---- names are unique per account, not globally ----
ALTER TABLE categories DROP CONSTRAINT categories_name_key;
ALTER TABLE categories ADD CONSTRAINT uq_categories_account_name UNIQUE (account_id, name);

DROP INDEX uq_participants_name;
CREATE UNIQUE INDEX uq_participants_account_name ON participants (account_id, lower(name));

-- A participant is signed in with a Google account: one email identifies one participant,
-- and so one account. NULL means "not linked to a Google account yet".
ALTER TABLE participants
    ADD COLUMN email TEXT NULL CHECK (email IS NULL OR (email = lower(email) AND length(email) <= 254));
CREATE UNIQUE INDEX uq_participants_email ON participants (email) WHERE email IS NOT NULL;

-- ---- the database itself refuses cross-account references ----
-- Composite keys make every link between two rows carry the same account_id.
ALTER TABLE categories         ADD CONSTRAINT uq_categories_id_account         UNIQUE (id, account_id);
ALTER TABLE participants       ADD CONSTRAINT uq_participants_id_account       UNIQUE (id, account_id);
ALTER TABLE payment_methods    ADD CONSTRAINT uq_payment_methods_id_account    UNIQUE (id, account_id);
ALTER TABLE recurring_expenses ADD CONSTRAINT uq_recurring_expenses_id_account UNIQUE (id, account_id);

ALTER TABLE subcategories ADD CONSTRAINT fk_subcategories_category_account
    FOREIGN KEY (category_id, account_id) REFERENCES categories (id, account_id) ON DELETE RESTRICT;

ALTER TABLE payment_methods ADD CONSTRAINT fk_payment_methods_owner_account
    FOREIGN KEY (belongs_to, account_id) REFERENCES participants (id, account_id) ON DELETE RESTRICT;

ALTER TABLE recurring_expenses
    ADD CONSTRAINT fk_recurring_category_account       FOREIGN KEY (category_id, account_id)       REFERENCES categories (id, account_id)      ON DELETE RESTRICT,
    ADD CONSTRAINT fk_recurring_payment_method_account FOREIGN KEY (payment_method_id, account_id) REFERENCES payment_methods (id, account_id) ON DELETE RESTRICT,
    ADD CONSTRAINT fk_recurring_paid_by_account        FOREIGN KEY (paid_by_id, account_id)        REFERENCES participants (id, account_id)    ON DELETE RESTRICT;

ALTER TABLE expenses
    ADD CONSTRAINT fk_expenses_category_account       FOREIGN KEY (category_id, account_id)       REFERENCES categories (id, account_id)        ON DELETE RESTRICT,
    ADD CONSTRAINT fk_expenses_payment_method_account FOREIGN KEY (payment_method_id, account_id) REFERENCES payment_methods (id, account_id)   ON DELETE RESTRICT,
    ADD CONSTRAINT fk_expenses_paid_by_account        FOREIGN KEY (paid_by_id, account_id)        REFERENCES participants (id, account_id)      ON DELETE RESTRICT,
    ADD CONSTRAINT fk_expenses_recurring_account      FOREIGN KEY (recurring_expense_id, account_id) REFERENCES recurring_expenses (id, account_id) ON DELETE CASCADE;

-- ---- login sessions ----
-- The cookie holds a random token; only its SHA-256 hash is stored, so a database leak
-- cannot be replayed as a login. account_id is the account an admin is currently looking at.
CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    email      TEXT NOT NULL,
    name       TEXT NOT NULL DEFAULT '',
    account_id BIGINT NULL REFERENCES accounts(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX idx_sessions_email   ON sessions (email);
CREATE INDEX idx_sessions_expires ON sessions (expires_at);
