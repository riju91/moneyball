-- Participants: the people who pay for / own things.
CREATE TABLE participants (
    id         BIGSERIAL PRIMARY KEY,
    name       TEXT NOT NULL CHECK (length(btrim(name)) > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX uq_participants_name ON participants (lower(name));

INSERT INTO participants (name) VALUES ('Riju'), ('Maddy');

-- Payment methods: UPI, cash, net banking, cards, ...
CREATE TABLE payment_methods (
    id          BIGSERIAL PRIMARY KEY,
    type        TEXT NOT NULL CHECK (type IN
        ('UPI','CASH','NET_BANKING','CREDIT_CARD','DEBIT_CARD','WALLET','OTHER')),
    bank_name   TEXT NULL,
    last4       TEXT NULL CHECK (last4 IS NULL OR last4 ~ '^[0-9]{4}$'),
    nickname    TEXT NULL,
    belongs_to  BIGINT NULL REFERENCES participants(id) ON DELETE RESTRICT,
    expiry_date DATE NULL,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_payment_methods_belongs_to ON payment_methods (belongs_to);

-- Seed: shared methods have no owner; the sample cards are placeholders to edit.
INSERT INTO payment_methods (type, bank_name, last4, nickname, belongs_to, expiry_date) VALUES
    ('UPI',         NULL,        NULL,   NULL,                NULL,                                         NULL),
    ('CASH',        NULL,        NULL,   NULL,                NULL,                                         NULL),
    ('NET_BANKING', NULL,        NULL,   NULL,                NULL,                                         NULL),
    ('CREDIT_CARD', 'HDFC Bank', '1234', 'Riju''s credit card', (SELECT id FROM participants WHERE name = 'Riju'),  DATE '2028-08-31'),
    ('DEBIT_CARD',  'SBI',       '5678', 'Maddy''s debit card', (SELECT id FROM participants WHERE name = 'Maddy'), DATE '2027-11-30');

-- Keep WALLET/OTHER entries that old expenses may reference.
INSERT INTO payment_methods (type)
SELECT DISTINCT m FROM (
    SELECT payment_method AS m FROM expenses
    UNION SELECT payment_method FROM recurring_expenses
) u WHERE m IN ('WALLET', 'OTHER');

-- Expenses (and recurring series) now reference payment_methods and participants.
ALTER TABLE expenses
    ADD COLUMN payment_method_id BIGINT NULL REFERENCES payment_methods(id) ON DELETE RESTRICT,
    ADD COLUMN paid_by_id        BIGINT NULL REFERENCES participants(id)    ON DELETE RESTRICT;
ALTER TABLE recurring_expenses
    ADD COLUMN payment_method_id BIGINT NULL REFERENCES payment_methods(id) ON DELETE RESTRICT,
    ADD COLUMN paid_by_id        BIGINT NULL REFERENCES participants(id)    ON DELETE RESTRICT;

-- Map the old text values onto the first method of the same type.
UPDATE expenses e SET payment_method_id =
    (SELECT pm.id FROM payment_methods pm WHERE pm.type = e.payment_method ORDER BY pm.id LIMIT 1)
WHERE e.payment_method IS NOT NULL;
UPDATE recurring_expenses r SET payment_method_id =
    (SELECT pm.id FROM payment_methods pm WHERE pm.type = r.payment_method ORDER BY pm.id LIMIT 1)
WHERE r.payment_method IS NOT NULL;

ALTER TABLE expenses           DROP COLUMN payment_method;
ALTER TABLE recurring_expenses DROP COLUMN payment_method;

CREATE INDEX idx_expenses_payment_method ON expenses (payment_method_id);
CREATE INDEX idx_expenses_paid_by        ON expenses (paid_by_id);
