INSERT INTO categories (name, color) VALUES
  ('Food', '#f97316'), ('Transport', '#0ea5e9'), ('Bills', '#8b5cf6'),
  ('Shopping', '#ec4899'), ('Health', '#10b981'), ('Entertainment', '#eab308'),
  ('Other', '#64748b');

INSERT INTO subcategories (category_id, name)
SELECT c.id, s.name FROM categories c JOIN (VALUES
  ('Food','Groceries'), ('Food','Dining'), ('Food','Snacks'),
  ('Transport','Fuel'), ('Transport','Cab'), ('Transport','Public Transport'),
  ('Bills','Electricity'), ('Bills','Internet'), ('Bills','Phone'), ('Bills','Rent'),
  ('Shopping','Clothing'), ('Shopping','Electronics'), ('Shopping','Home'),
  ('Health','Medicine'), ('Health','Doctor'), ('Health','Fitness'),
  ('Entertainment','Movies'), ('Entertainment','Subscriptions'), ('Entertainment','Travel'),
  ('Other','Miscellaneous')
) AS s(cat, name) ON s.cat = c.name;
