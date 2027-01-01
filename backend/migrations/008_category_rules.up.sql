-- Category rules: "when the payee contains one of these words, file it under this category and
-- subcategory". They belong to an account, are edited on the web page, and are handed to the
-- apps that send drafts together with the category and payment method lists.
--
-- A rule points at a real category (and optionally one of its subcategories) by id, so it can
-- never name something the account does not have. Whether a rule is for money spent or money
-- received follows from its category's type (INCOME = received), so there is no direction column.
-- Rules are tried in position order and the first match wins.
-- Requires PostgreSQL 15 or newer (ON DELETE SET NULL with a column list).
CREATE TABLE category_rules (
    id             BIGSERIAL PRIMARY KEY,
    account_id     BIGINT NOT NULL REFERENCES accounts(id) ON DELETE RESTRICT,
    position       INTEGER NOT NULL CHECK (position > 0),
    keywords       TEXT[] NOT NULL CHECK (cardinality(keywords) BETWEEN 1 AND 20),
    category_id    BIGINT NOT NULL,
    subcategory_id BIGINT NULL,
    merchant       TEXT NOT NULL DEFAULT '' CHECK (length(merchant) <= 100),  -- the name to show instead of the payee text
    anywhere       BOOLEAN NOT NULL DEFAULT FALSE,                            -- also look in the rest of the message
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- the category is in the rule's own account; deleting the category deletes its rules
    CONSTRAINT fk_rule_category_account     FOREIGN KEY (category_id, account_id)     REFERENCES categories (id, account_id)      ON DELETE CASCADE,
    -- the subcategory is under that category; deleting it leaves the rule filing into the category alone
    CONSTRAINT fk_rule_subcategory_category FOREIGN KEY (subcategory_id, category_id) REFERENCES subcategories (id, category_id) ON DELETE SET NULL (subcategory_id)
);
CREATE INDEX idx_category_rules_account ON category_rules (account_id, position, id);
