-- Category rules for a demo account of the LOCAL dev database, written against the categories that
-- seed-demo.sql creates. Never run this against production.
--
--   make seed-demo-rules                 # account 2: replaces that account's rules with the demo set
--   make seed-demo-rules ACCOUNT_ID=3
--
-- seed-demo.sql runs it at the end, so `make seed-demo` gives an account its rules as well. It only
-- touches category_rules, so it is safe to run again on an account that already has entries.
-- Order matters (the first match wins), so the specific rules come before the general ones.

\set ON_ERROR_STOP on
\if :{?account_id}
\else
  \set account_id 2
\endif

BEGIN;
SELECT set_config('demo.rules_account', :'account_id', true);

DO $$
DECLARE
  acc bigint := current_setting('demo.rules_account')::bigint;
  r record;
  c bigint; s bigint; n int := 0;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM accounts WHERE id = acc) THEN
    RAISE EXCEPTION 'account % does not exist', acc;
  END IF;
  IF NOT EXISTS (SELECT 1 FROM categories WHERE account_id = acc) THEN
    RAISE EXCEPTION 'account % has no categories: run make seed-demo first', acc;
  END IF;
  DELETE FROM category_rules WHERE account_id = acc;

  FOR r IN SELECT * FROM (VALUES
    -- money spent ------------------------------------------------------------------------------
    (ARRAY['swiggy','zomato','eatsure','magicpin'],                    'Food & Dining', 'Food Delivery',   'Food delivery',  false),
    (ARRAY['bigbasket','big basket'],                                  'Food & Dining', 'Groceries',       'BigBasket',      false),
    (ARRAY['blinkit','zepto','instamart','dmart','d mart','jiomart'],  'Food & Dining', 'Groceries',       NULL,             false),
    (ARRAY['starbucks','third wave','blue tokai','chai point','cafe coffee day','ccd'], 'Food & Dining', 'Coffee & Snacks', 'Cafe', false),
    (ARRAY['dominos','pizza hut','mcdonalds','kfc','burger king','barbeque nation','restaurant'], 'Food & Dining', 'Restaurants', NULL, false),
    (ARRAY['rent','landlord'],                                         'Housing',       'Rent',            NULL,             true),
    (ARRAY['bescom','tata power','adani electricity','electricity bill'], 'Housing',    'Electricity',     NULL,             true),
    (ARRAY['airtel xstream','act fibernet','jiofiber','broadband'],    'Housing',       'Internet',        NULL,             true),
    (ARRAY['society maintenance','apartment maintenance'],             'Housing',       'Maintenance',     NULL,             true),
    (ARRAY['uber','ola','rapido','meru'],                              'Transport',     'Cab / Auto',      NULL,             false),
    (ARRAY['indian oil','iocl','hpcl','bpcl','shell','petrol pump'],   'Transport',     'Fuel',            'Fuel stop',      false),
    (ARRAY['metro','bmtc','redbus','irctc'],                           'Transport',     'Metro & Bus',     NULL,             false),
    (ARRAY['service centre','service center','car service','bike service'], 'Transport', 'Vehicle Service', NULL,            true),
    (ARRAY['myntra','ajio','zara','uniqlo','h&m'],                     'Shopping',      'Clothing',        NULL,             false),
    (ARRAY['croma','reliance digital','apple store','samsung'],        'Shopping',      'Electronics',     NULL,             false),
    (ARRAY['ikea','pepperfry','urban ladder'],                         'Shopping',      'Home Decor',      NULL,             false),
    (ARRAY['apollo','practo','clinic','hospital'],                     'Health',        'Doctor',          NULL,             false),
    (ARRAY['pharmeasy','1mg','netmeds','medplus','pharmacy'],          'Health',        'Pharmacy',        NULL,             false),
    (ARRAY['cult fit','cultfit','gym'],                                'Health',        'Gym',             'Gym',            false),
    (ARRAY['bookmyshow','pvr','inox'],                                 'Entertainment', 'Movies',          NULL,             false),
    (ARRAY['netflix','spotify','hotstar','prime video','youtube premium','jiocinema'], 'Entertainment', 'Streaming', NULL,    false),
    (ARRAY['makemytrip','goibibo','cleartrip','airbnb','oyo','indigo'], 'Entertainment', 'Travel & Trips', NULL,             false),
    (ARRAY['udemy','coursera','unacademy'],                            'Education',     'Courses',         NULL,             false),
    (ARRAY['crossword','kindle'],                                      'Education',     'Books',           NULL,             false),
    (ARRAY['zerodha','groww','kuvera','mutual fund','sip'],            'Equity',        'Mutual Fund',     NULL,             true),
    (ARRAY['ppf'],                                                     'Debt',          'PPF',             NULL,             true),
    (ARRAY['fixed deposit'],                                           'Debt',          'Fixed Deposit',   NULL,             true),
    (ARRAY['sovereign gold','sgb','gold etf'],                         'Gold',          'Funds / Bonds',   NULL,             true),
    (ARRAY['tanishq','malabar gold','kalyan jewellers'],               'Gold',          'Physical',        NULL,             false),
    (ARRAY['augmont','digital gold'],                                  'Gold',          'Digital',         NULL,             true),
    -- money received ----------------------------------------------------------------------------
    (ARRAY['bonus','incentive'],                                       'Salary',        'Bonus',           NULL,             true),
    (ARRAY['reimbursement','reimb','expense claim'],                   'Salary',        'Reimbursement',   NULL,             true),
    (ARRAY['salary','sal cr','payroll'],                               'Salary',        'Salary',          NULL,             true),
    (ARRAY['freelance','invoice'],                                     'Side Income',   'Freelance',       NULL,             true),
    (ARRAY['interest','int.pd','int pd'],                              'Side Income',   'Interest',        NULL,             true),
    (ARRAY['cashback','cash back'],                                    'Side Income',   'Cashback',        NULL,             true)
  ) AS v(kw, cat, sub, merchant, anywhere)
  LOOP
    SELECT id INTO c FROM categories WHERE account_id = acc AND name = r.cat;
    IF c IS NULL THEN RAISE EXCEPTION 'account % has no category "%": run make seed-demo RESET=1 first', acc, r.cat; END IF;
    SELECT id INTO s FROM subcategories WHERE account_id = acc AND category_id = c AND name = r.sub;
    IF s IS NULL THEN RAISE EXCEPTION 'category "%" has no subcategory "%"', r.cat, r.sub; END IF;
    n := n + 1;
    INSERT INTO category_rules (account_id, position, keywords, category_id, subcategory_id, merchant, anywhere)
    VALUES (acc, n, r.kw, c, s, COALESCE(r.merchant, ''), r.anywhere);
  END LOOP;
END $$;

SELECT 'category rules' AS what, count(*) FROM category_rules WHERE account_id = :account_id;
COMMIT;
