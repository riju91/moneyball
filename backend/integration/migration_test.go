//go:build integration

package integration

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgconn"

	"moneyball/backend/internal/db"
	"moneyball/backend/migrations"
)

// Migration 006 runs against databases that already hold data (your dev database, production):
// everything must land in one default account with nothing lost, and the new rules must hold.
func TestMigration006MovesExistingDataIntoADefaultAccount(t *testing.T) {
	ctx := context.Background()
	const name = "moneyball_test_migration"
	if _, err := pool.Exec(ctx, `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`); err != nil {
		t.Skipf("cannot manage a scratch database (%v)", err)
	}
	if _, err := pool.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Skipf("cannot create a scratch database (%v)", err)
	}
	defer pool.Exec(context.Background(), `DROP DATABASE IF EXISTS `+name+` WITH (FORCE)`) //nolint:errcheck

	cfg := dbCfg
	cfg.Name = name
	mp, err := db.Connect(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mp.Close()

	// the schema as it was before accounts existed
	old := fstest.MapFS{}
	entries, _ := fs.ReadDir(migrations.FS, ".")
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".up.sql") && e.Name() < "006" {
			b, _ := fs.ReadFile(migrations.FS, e.Name())
			old[e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := db.Migrate(ctx, mp, old); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO expenses (expense_date, amount_paise, category_id, subcategory_id, payment_method_id, paid_by_id)
		 SELECT DATE '2026-01-05', 12345, c.id, s.id, 1, 1 FROM categories c JOIN subcategories s ON s.category_id = c.id
		 WHERE c.name = 'Food' AND s.name = 'Groceries'`,
		`INSERT INTO recurring_expenses (frequency, start_date, occurrences, amount_paise, category_id, subcategory_id)
		 SELECT 'MONTHLY', DATE '2026-02-01', 3, 500, c.id, s.id FROM categories c JOIN subcategories s ON s.category_id = c.id
		 WHERE c.name = 'Bills' AND s.name = 'Rent'`,
		`INSERT INTO expenses (expense_date, amount_paise, category_id, subcategory_id, recurring_expense_id)
		 SELECT d, 500, r.category_id, r.subcategory_id, r.id FROM recurring_expenses r,
		 unnest(ARRAY[DATE '2026-02-01', DATE '2026-03-01', DATE '2026-04-01']) AS d`,
	} {
		if _, err := mp.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	counts := func() map[string]int {
		out := map[string]int{}
		for _, tbl := range []string{"categories", "subcategories", "participants", "payment_methods", "recurring_expenses", "expenses"} {
			var n int
			if err := mp.QueryRow(ctx, `SELECT count(*) FROM `+tbl).Scan(&n); err != nil {
				t.Fatal(err)
			}
			out[tbl] = n
		}
		return out
	}
	before := counts()
	if before["expenses"] != 4 || before["categories"] < 10 || before["participants"] != 2 {
		t.Fatalf("setup: %v", before)
	}

	if err := db.Migrate(ctx, mp, migrations.FS); err != nil { // applies 006
		t.Fatal(err)
	}

	after := counts()
	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s: %d rows before, %d after: nothing may be lost", k, v, after[k])
		}
	}
	var accounts int
	var defID int64
	var defName string
	if err := mp.QueryRow(ctx, `SELECT count(*), min(id), min(name) FROM accounts`).Scan(&accounts, &defID, &defName); err != nil || accounts != 1 || defName != "Default" {
		t.Fatalf("one default account expected: %d %q %v", accounts, defName, err)
	}
	for tbl := range before {
		var stray int
		if err := mp.QueryRow(ctx, `SELECT count(*) FROM `+tbl+` WHERE account_id IS DISTINCT FROM $1`, defID).Scan(&stray); err != nil || stray != 0 {
			t.Errorf("%s: %d rows outside the default account (%v)", tbl, stray, err)
		}
	}
	// existing people have no Google email yet: the admin links them afterwards
	var emails int
	_ = mp.QueryRow(ctx, `SELECT count(email) FROM participants`).Scan(&emails)
	if emails != 0 {
		t.Errorf("existing participants must start unlinked: %d", emails)
	}

	// the new rules hold on the upgraded data
	var second int64
	if err := mp.QueryRow(ctx, `INSERT INTO accounts (name) VALUES ('Second') RETURNING id`).Scan(&second); err != nil {
		t.Fatal(err)
	}
	if _, err := mp.Exec(ctx, `INSERT INTO categories (account_id, name) VALUES ($1, 'Food')`, second); err != nil {
		t.Errorf("category names are per account, 'Food' must be allowed in a second one: %v", err)
	}
	if _, err := mp.Exec(ctx, `INSERT INTO categories (account_id, name) VALUES ($1, 'Food')`, second); err == nil {
		t.Error("a duplicate inside one account must still fail")
	}
	if _, err := mp.Exec(ctx, `INSERT INTO participants (account_id, name) VALUES ($1, 'Riju')`, second); err != nil {
		t.Errorf("participant names are per account: %v", err)
	}
	if _, err := mp.Exec(ctx, `UPDATE participants SET email='a@example.com' WHERE name='Riju' AND account_id=$1`, defID); err != nil {
		t.Fatal(err)
	}
	if _, err := mp.Exec(ctx, `UPDATE participants SET email='A@example.com' WHERE name='Maddy' AND account_id=$1`, defID); err == nil {
		t.Error("emails must be stored lower-case")
	}
	if _, err := mp.Exec(ctx, `UPDATE participants SET email='a@example.com' WHERE account_id=$1`, second); err == nil {
		t.Error("one email, one participant across all accounts")
	}
	_, err = mp.Exec(ctx, `INSERT INTO expenses (account_id, expense_date, amount_paise, category_id, subcategory_id)
		SELECT $1, DATE '2026-01-01', 1, c.id, s.id FROM categories c JOIN subcategories s ON s.category_id = c.id
		WHERE c.account_id = $2 LIMIT 1`, second, defID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23503" {
		t.Errorf("a second-account entry on a Default-account category must be refused: %v", err)
	}
	if _, err := mp.Exec(ctx, `INSERT INTO sessions (token_hash, email, expires_at) VALUES ('h', 'a@example.com', now() + interval '1 hour')`); err != nil {
		t.Errorf("sessions table: %v", err)
	}
}
