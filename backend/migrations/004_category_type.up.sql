ALTER TABLE categories
    ADD COLUMN type TEXT NOT NULL DEFAULT 'EXPENSE'
        CHECK (type IN ('INCOME', 'EXPENSE', 'INVESTMENT'));

-- starter income / investment categories (existing categories stay EXPENSE)
INSERT INTO categories (name, color, type) VALUES
  ('Salary', '#16a34a', 'INCOME'),
  ('Other Income', '#22c55e', 'INCOME'),
  ('Investments', '#2563eb', 'INVESTMENT')
ON CONFLICT (name) DO NOTHING;

INSERT INTO subcategories (category_id, name)
SELECT c.id, s.name FROM categories c JOIN (VALUES
  ('Salary','Monthly Salary'), ('Salary','Bonus'),
  ('Other Income','Freelance'), ('Other Income','Interest'), ('Other Income','Dividends'), ('Other Income','Gifts'),
  ('Investments','Stocks'), ('Investments','Mutual Funds'), ('Investments','Fixed Deposit'), ('Investments','Gold'), ('Investments','PPF / EPF')
) AS s(cat, name) ON s.cat = c.name
ON CONFLICT (category_id, name) DO NOTHING;
