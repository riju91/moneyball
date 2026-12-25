CREATE TABLE recurring_expenses (
    id             BIGSERIAL PRIMARY KEY,
    frequency      TEXT NOT NULL CHECK (frequency IN ('WEEKLY','MONTHLY')),
    start_date     DATE NOT NULL,
    occurrences    INT  NOT NULL CHECK (occurrences BETWEEN 2 AND 52),
    payment_method TEXT NULL CHECK (payment_method IS NULL OR payment_method IN
        ('UPI','CREDIT_CARD','DEBIT_CARD','CASH','NET_BANKING','WALLET','OTHER')),
    amount_paise   BIGINT NOT NULL CHECK (amount_paise > 0),
    category_id    BIGINT NOT NULL REFERENCES categories(id) ON DELETE RESTRICT,
    subcategory_id BIGINT NOT NULL,
    description    TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    FOREIGN KEY (subcategory_id, category_id)
        REFERENCES subcategories (id, category_id) ON DELETE RESTRICT
);

ALTER TABLE expenses
    ADD COLUMN recurring_expense_id BIGINT NULL
        REFERENCES recurring_expenses(id) ON DELETE CASCADE;

CREATE INDEX idx_expenses_recurring ON expenses (recurring_expense_id);
