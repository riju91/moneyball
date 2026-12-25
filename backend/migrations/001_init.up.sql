CREATE TABLE categories (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    color      TEXT NOT NULL DEFAULT '#6366f1',
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE subcategories (
    id          BIGSERIAL PRIMARY KEY,
    category_id BIGINT NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    name        TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (category_id, name),
    UNIQUE (id, category_id)
);

CREATE TABLE expenses (
    id             BIGSERIAL PRIMARY KEY,
    expense_date   DATE NOT NULL,
    payment_method TEXT NULL CHECK (payment_method IS NULL OR payment_method IN
        ('UPI','CREDIT_CARD','DEBIT_CARD','CASH','NET_BANKING','WALLET','OTHER')),
    amount_paise   BIGINT NOT NULL CHECK (amount_paise > 0),
    category_id    BIGINT NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    subcategory_id BIGINT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the subcategory must belong to the chosen category
    FOREIGN KEY (subcategory_id, category_id)
        REFERENCES subcategories (id, category_id) ON DELETE RESTRICT
);

CREATE INDEX idx_expenses_date        ON expenses (expense_date);
CREATE INDEX idx_expenses_category    ON expenses (category_id);
CREATE INDEX idx_expenses_subcategory ON expenses (subcategory_id);
