-- Demo data for the charts: categories, payment methods and about a year of income, expenses and
-- investments for ONE account of the LOCAL dev database. Never run this against production.
--
--   make seed-demo                 # fills account 2 (refuses if the account already has data)
--   make seed-demo ACCOUNT_ID=3    # another account
--   make seed-demo RESET=1         # first removes that account's expenses, series, payment methods and categories
--
-- It also gives the account its category rules (seed-demo-rules.sql).
-- Participants are not touched: the account's first two participants are used as the payers.
-- Dates are relative to today (the last 12 full months plus the current month), and amounts vary
-- deterministically, so running it again gives the same shape.

\set ON_ERROR_STOP on
\if :{?account_id}
\else
  \set account_id 2
\endif
\if :{?reset}
\else
  \set reset 0
\endif

BEGIN;
SELECT set_config('demo.account', :'account_id', true), set_config('demo.reset', :'reset', true);

-- deterministic "random" number in [0,1) from a text seed
CREATE FUNCTION pg_temp.r(seed text) RETURNS numeric LANGUAGE sql IMMUTABLE AS
$$ SELECT (abs(hashtext(seed))::numeric % 10000) / 10000 $$;

-- add one entry for the demo account; skips dates in the future; pm / payer are looked up by name
CREATE FUNCTION pg_temp.ins(d date, rupees numeric, cat text, sub text, pm text, payer int, descr text)
RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  acc bigint := current_setting('demo.account')::bigint;
  c bigint; s bigint; p bigint; w bigint;
BEGIN
  IF d > current_date THEN RETURN; END IF;
  SELECT id INTO c FROM categories WHERE account_id = acc AND name = cat;
  SELECT id INTO s FROM subcategories WHERE account_id = acc AND category_id = c AND name = sub;
  IF c IS NULL OR s IS NULL THEN RAISE EXCEPTION 'unknown category/subcategory: % / %', cat, sub; END IF;
  IF pm IS NOT NULL THEN
    SELECT id INTO p FROM payment_methods WHERE account_id = acc AND nickname = pm;
    IF p IS NULL THEN RAISE EXCEPTION 'unknown payment method: %', pm; END IF;
  END IF;
  SELECT id INTO w FROM participants WHERE account_id = acc ORDER BY id OFFSET payer - 1 LIMIT 1;
  INSERT INTO expenses (expense_date, amount_paise, category_id, subcategory_id, description,
                        payment_method_id, paid_by_id, account_id)
  VALUES (d, round(rupees) * 100, c, s, descr, p, w, acc);
END $$;

DO $$
DECLARE
  acc bigint := current_setting('demo.account')::bigint;
  mi int; ms date; mo int; k int;
  p1 bigint; p2 bigint;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM accounts WHERE id = acc) THEN
    RAISE EXCEPTION 'account % does not exist', acc;
  END IF;
  SELECT id INTO p1 FROM participants WHERE account_id = acc ORDER BY id OFFSET 0 LIMIT 1;
  SELECT id INTO p2 FROM participants WHERE account_id = acc ORDER BY id OFFSET 1 LIMIT 1;
  IF p2 IS NULL THEN RAISE EXCEPTION 'account % needs at least two participants', acc; END IF;

  IF current_setting('demo.reset') = '1' THEN
    DELETE FROM expenses WHERE account_id = acc;
    DELETE FROM recurring_expenses WHERE account_id = acc;
    DELETE FROM payment_methods WHERE account_id = acc;
    DELETE FROM subcategories WHERE account_id = acc;
    DELETE FROM categories WHERE account_id = acc;
  ELSIF EXISTS (SELECT 1 FROM categories WHERE account_id = acc)
     OR EXISTS (SELECT 1 FROM payment_methods WHERE account_id = acc)
     OR EXISTS (SELECT 1 FROM expenses WHERE account_id = acc) THEN
    RAISE EXCEPTION 'account % already has data; run with RESET=1 to replace it', acc;
  END IF;

  -- ---------- categories and subcategories ----------
  CREATE TEMP TABLE seed_cat (name text, type text, color text, subs text[]) ON COMMIT DROP;
  INSERT INTO seed_cat VALUES
    ('Salary',        'INCOME',     '#16a34a', ARRAY['Salary','Bonus','Reimbursement']),
    ('Side Income',   'INCOME',     '#0d9488', ARRAY['Freelance','Interest','Cashback']),
    ('Food & Dining', 'EXPENSE',    '#f97316', ARRAY['Groceries','Restaurants','Coffee & Snacks','Food Delivery']),
    ('Housing',       'EXPENSE',    '#8b5cf6', ARRAY['Rent','Electricity','Internet','Maintenance']),
    ('Transport',     'EXPENSE',    '#0ea5e9', ARRAY['Fuel','Cab / Auto','Metro & Bus','Vehicle Service']),
    ('Shopping',      'EXPENSE',    '#ec4899', ARRAY['Clothing','Electronics','Home Decor']),
    ('Health',        'EXPENSE',    '#ef4444', ARRAY['Doctor','Pharmacy','Gym']),
    ('Entertainment', 'EXPENSE',    '#eab308', ARRAY['Movies','Streaming','Travel & Trips']),
    ('Education',     'EXPENSE',    '#14b8a6', ARRAY['Courses','Books']),
    ('Equity',        'INVESTMENT', '#2563eb', ARRAY['Mutual Fund','Stocks','International']),
    ('Debt',          'INVESTMENT', '#0891b2', ARRAY['PPF','Fixed Deposit','Bonds']),
    ('Gold',          'INVESTMENT', '#d97706', ARRAY['Physical','Digital','Funds / Bonds']);

  INSERT INTO categories (name, color, type, account_id)
    SELECT name, color, type, acc FROM seed_cat;
  INSERT INTO subcategories (category_id, name, account_id)
    SELECT c.id, s.sub, acc FROM seed_cat sc
    JOIN categories c ON c.account_id = acc AND c.name = sc.name
    CROSS JOIN LATERAL unnest(sc.subs) AS s(sub);

  -- ---------- payment methods ----------
  INSERT INTO payment_methods (type, bank_name, last4, nickname, belongs_to, expiry_date, is_active, account_id) VALUES
    ('UPI',         'HDFC Bank',  NULL,   'GPay UPI',         p1, NULL,         true,  acc),
    ('UPI',         'ICICI Bank', NULL,   'PhonePe UPI',      p2, NULL,         true,  acc),
    ('CASH',        NULL,         NULL,   'Cash',             NULL, NULL,       true,  acc),
    ('CREDIT_CARD', 'HDFC Bank',  '4321', 'HDFC Regalia',     p1, (current_date + interval '2 years 8 months')::date, true, acc),
    ('CREDIT_CARD', 'ICICI Bank', '8810', 'ICICI Amazon Pay', p2, (current_date + interval '3 years')::date,          true, acc),
    ('DEBIT_CARD',  'SBI',        '2209', 'SBI Debit',        p1, (current_date + interval '1 year 5 months')::date,  true, acc),
    ('NET_BANKING', 'HDFC Bank',  NULL,   'HDFC NetBanking',  p1, NULL,         true,  acc),
    ('WALLET',      'Paytm',      NULL,   'Paytm Wallet',     p2, NULL,         true,  acc),
    ('CREDIT_CARD', 'Axis Bank',  '7754', 'Old Axis Card',    p1, (current_date - interval '5 months')::date, false, acc);

  -- ---------- entries: the last 12 full months and the current one ----------
  FOR mi IN REVERSE 12..0 LOOP
    ms := (date_trunc('month', current_date) - make_interval(months => mi))::date;
    mo := extract(month FROM ms)::int;

    -- income
    PERFORM pg_temp.ins(ms, 185000 + (12 - mi) * 500, 'Salary', 'Salary', 'HDFC NetBanking', 1, 'Monthly salary');
    PERFORM pg_temp.ins(ms, 78000, 'Salary', 'Salary', NULL, 2, 'Monthly salary');
    IF mo IN (3, 12) THEN PERFORM pg_temp.ins(ms + 14, 60000 + pg_temp.r('bonus'||mi) * 20000, 'Salary', 'Bonus', 'HDFC NetBanking', 1, 'Performance bonus'); END IF;
    IF mi % 3 = 1 THEN PERFORM pg_temp.ins(ms + 19, 3000 + pg_temp.r('reimb'||mi) * 6000, 'Salary', 'Reimbursement', 'HDFC NetBanking', 1, 'Travel reimbursement'); END IF;
    IF mi % 2 = 0 THEN PERFORM pg_temp.ins(ms + 24, 12000 + pg_temp.r('free'||mi) * 18000, 'Side Income', 'Freelance', 'HDFC NetBanking', 2, 'Freelance project'); END IF;
    IF mo IN (3, 6, 9, 12) THEN PERFORM pg_temp.ins(ms + 27, 2800 + pg_temp.r('int'||mi) * 1200, 'Side Income', 'Interest', 'HDFC NetBanking', 1, 'Savings account interest'); END IF;
    PERFORM pg_temp.ins(ms + 20, 200 + pg_temp.r('cb'||mi) * 600, 'Side Income', 'Cashback', 'HDFC Regalia', 1, 'Card cashback');

    -- housing and bills
    PERFORM pg_temp.ins(ms + 4,  32000, 'Housing', 'Rent', 'HDFC NetBanking', 1, 'Monthly rent');
    PERFORM pg_temp.ins(ms + 6,  2500,  'Housing', 'Maintenance', 'GPay UPI', 1, 'Society maintenance');
    PERFORM pg_temp.ins(ms + 9,  round((1800 + pg_temp.r('elec'||mi) * 1600) / 10) * 10, 'Housing', 'Electricity', 'GPay UPI', 2, 'Electricity bill');
    PERFORM pg_temp.ins(ms + 11, 999,   'Housing', 'Internet', 'PhonePe UPI', 2, 'Broadband');

    -- food
    FOREACH k IN ARRAY ARRAY[1, 8, 14, 21, 27] LOOP
      PERFORM pg_temp.ins(ms + k, round((1200 + pg_temp.r('gro'||mi||k) * 2300) / 10) * 10, 'Food & Dining', 'Groceries',
        (ARRAY['GPay UPI','HDFC Regalia','PhonePe UPI'])[1 + (k % 3)], 1 + (k % 2), 'Groceries');
    END LOOP;
    FOREACH k IN ARRAY ARRAY[5, 12, 19, 25] LOOP
      PERFORM pg_temp.ins(ms + k, round((600 + pg_temp.r('res'||mi||k) * 2200) / 10) * 10, 'Food & Dining', 'Restaurants',
        (ARRAY['HDFC Regalia','ICICI Amazon Pay','Cash'])[1 + (k % 3)], 1 + (k % 2), 'Dinner out');
    END LOOP;
    FOREACH k IN ARRAY ARRAY[2, 7, 13, 18, 23, 28] LOOP
      PERFORM pg_temp.ins(ms + k, round((150 + pg_temp.r('cof'||mi||k) * 300) / 10) * 10, 'Food & Dining', 'Coffee & Snacks',
        (ARRAY['Cash','GPay UPI','Paytm Wallet'])[1 + (k % 3)], 1 + (k % 2), 'Coffee and snacks');
    END LOOP;
    FOREACH k IN ARRAY ARRAY[3, 10, 16, 24] LOOP
      PERFORM pg_temp.ins(ms + k, round((300 + pg_temp.r('del'||mi||k) * 600) / 10) * 10, 'Food & Dining', 'Food Delivery', 'PhonePe UPI', 2, 'Food delivery order');
    END LOOP;

    -- transport
    FOREACH k IN ARRAY ARRAY[7, 22] LOOP
      PERFORM pg_temp.ins(ms + k, round((2000 + pg_temp.r('fuel'||mi||k) * 1500) / 10) * 10, 'Transport', 'Fuel', 'HDFC Regalia', 1, 'Fuel');
    END LOOP;
    FOREACH k IN ARRAY ARRAY[4, 11, 17, 26] LOOP
      PERFORM pg_temp.ins(ms + k, round((150 + pg_temp.r('cab'||mi||k) * 450) / 10) * 10, 'Transport', 'Cab / Auto',
        (ARRAY['GPay UPI','PhonePe UPI'])[1 + (k % 2)], 1 + (k % 2), 'Cab ride');
    END LOOP;
    FOREACH k IN ARRAY ARRAY[1, 15, 29] LOOP
      PERFORM pg_temp.ins(ms + k, round((100 + pg_temp.r('met'||mi||k) * 200) / 10) * 10, 'Transport', 'Metro & Bus', 'Cash', 2, 'Metro card top-up');
    END LOOP;
    IF mi % 4 = 2 THEN PERFORM pg_temp.ins(ms + 17, 4500 + pg_temp.r('svc'||mi) * 3000, 'Transport', 'Vehicle Service', 'ICICI Amazon Pay', 1, 'Car service'); END IF;

    -- shopping
    PERFORM pg_temp.ins(ms + 13, round((1500 + pg_temp.r('clo'||mi) * 4500) / 10) * 10, 'Shopping', 'Clothing', 'ICICI Amazon Pay', 2, 'Clothes');
    IF mi % 2 = 0 THEN PERFORM pg_temp.ins(ms + 23, round((1200 + pg_temp.r('clo2'||mi) * 3000) / 10) * 10, 'Shopping', 'Clothing', 'HDFC Regalia', 1, 'Shoes and accessories'); END IF;
    IF mo IN (10, 11) THEN PERFORM pg_temp.ins(ms + 11, round(15000 + pg_temp.r('elc'||mi) * 45000), 'Shopping', 'Electronics', 'ICICI Amazon Pay', 1, 'Festival sale purchase');
    ELSIF mi % 5 = 3 THEN PERFORM pg_temp.ins(ms + 11, round(5000 + pg_temp.r('elc'||mi) * 12000), 'Shopping', 'Electronics', 'HDFC Regalia', 1, 'Gadget'); END IF;
    IF mi % 3 = 0 THEN PERFORM pg_temp.ins(ms + 18, round(2000 + pg_temp.r('dec'||mi) * 6000), 'Shopping', 'Home Decor', 'GPay UPI', 2, 'Home decor'); END IF;

    -- health
    PERFORM pg_temp.ins(ms + 3,  2500, 'Health', 'Gym', 'PhonePe UPI', 2, 'Gym membership');
    PERFORM pg_temp.ins(ms + 15, round((300 + pg_temp.r('pha'||mi) * 1200) / 10) * 10, 'Health', 'Pharmacy', 'GPay UPI', 1, 'Pharmacy');
    IF mi % 4 = 1 THEN PERFORM pg_temp.ins(ms + 20, round((700 + pg_temp.r('doc'||mi) * 1300) / 10) * 10, 'Health', 'Doctor', 'SBI Debit', 1, 'Doctor consultation'); END IF;

    -- entertainment
    PERFORM pg_temp.ins(ms + 8,  649, 'Entertainment', 'Streaming', 'HDFC Regalia', 1, 'Streaming subscription');
    PERFORM pg_temp.ins(ms + 8,  199, 'Entertainment', 'Streaming', 'ICICI Amazon Pay', 2, 'Music subscription');
    FOREACH k IN ARRAY ARRAY[14, 21] LOOP
      PERFORM pg_temp.ins(ms + k, round((500 + pg_temp.r('mov'||mi||k) * 700) / 10) * 10, 'Entertainment', 'Movies', 'PhonePe UPI', 1 + (k % 2), 'Movie night');
    END LOOP;
    IF mo IN (5, 10, 12) THEN
      PERFORM pg_temp.ins(ms + 9,  round(20000 + pg_temp.r('trip'||mi) * 25000), 'Entertainment', 'Travel & Trips', 'HDFC Regalia', 1, 'Trip: flights and hotel');
      PERFORM pg_temp.ins(ms + 12, round(4000 + pg_temp.r('trip2'||mi) * 6000),  'Entertainment', 'Travel & Trips', 'Cash', 2, 'Trip: local spending');
    END IF;

    -- education
    IF mi % 6 = 2 THEN PERFORM pg_temp.ins(ms + 10, 4999, 'Education', 'Courses', 'ICICI Amazon Pay', 2, 'Online course'); END IF;
    IF mi % 4 = 0 THEN PERFORM pg_temp.ins(ms + 22, round((400 + pg_temp.r('book'||mi) * 900) / 10) * 10, 'Education', 'Books', 'Cash', 1, 'Books'); END IF;

    -- investments
    PERFORM pg_temp.ins(ms + 2,  25000, 'Equity', 'Mutual Fund', 'HDFC NetBanking', 1, 'Monthly SIP');
    IF mi % 3 = 1 THEN PERFORM pg_temp.ins(ms + 16, round(10000 + pg_temp.r('stk'||mi) * 30000), 'Equity', 'Stocks', 'HDFC NetBanking', 1, 'Direct equity buy'); END IF;
    IF mi % 3 = 0 THEN PERFORM pg_temp.ins(ms + 20, 15000, 'Equity', 'International', 'HDFC NetBanking', 2, 'US index fund'); END IF;
    PERFORM pg_temp.ins(ms + 5,  12500, 'Debt', 'PPF', 'HDFC NetBanking', 1, 'PPF deposit');
    IF mi IN (2, 8) THEN PERFORM pg_temp.ins(ms + 12, 100000, 'Debt', 'Fixed Deposit', 'HDFC NetBanking', 1, 'Fixed deposit'); END IF;
    IF mi % 6 = 4 THEN PERFORM pg_temp.ins(ms + 24, 20000, 'Debt', 'Bonds', 'HDFC NetBanking', 2, 'Corporate bonds'); END IF;
    PERFORM pg_temp.ins(ms + 9,  5000, 'Gold', 'Digital', 'GPay UPI', 2, 'Digital gold');
    IF mi % 3 = 1 THEN PERFORM pg_temp.ins(ms + 27, 10000, 'Gold', 'Funds / Bonds', 'HDFC NetBanking', 1, 'Gold fund'); END IF;
    IF mo = 11 THEN PERFORM pg_temp.ins(ms + 2, 60000, 'Gold', 'Physical', 'ICICI Amazon Pay', 1, 'Gold coins for the festival'); END IF;
  END LOOP;
END $$;

-- summary of what was created
SELECT 'categories' AS what, count(*) FROM categories WHERE account_id = :account_id
UNION ALL SELECT 'subcategories', count(*) FROM subcategories WHERE account_id = :account_id
UNION ALL SELECT 'payment methods', count(*) FROM payment_methods WHERE account_id = :account_id
UNION ALL SELECT 'entries', count(*) FROM expenses WHERE account_id = :account_id;
SELECT c.type, count(*) AS entries, round(sum(e.amount_paise) / 100.0) AS total_rupees
FROM expenses e JOIN categories c ON c.id = e.category_id
WHERE e.account_id = :account_id GROUP BY c.type ORDER BY c.type;
SELECT min(expense_date) AS first_entry, max(expense_date) AS last_entry FROM expenses WHERE account_id = :account_id;
COMMIT;

-- the category rules that go with these categories
\ir seed-demo-rules.sql
