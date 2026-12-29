package store

import (
	"context"
	"os"
	"strings"
	"testing"
)

func TestSupplierMasterMigration(t *testing.T) {
	b, err := os.ReadFile("../../migrations/003_supplier_master.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(b))
	for _, needle := range []string{
		"create table if not exists supplier_master",
		"create table if not exists supplier_payment",
		"client_id",
		"bsb_token",
		"account_token",
		"primary key (client_id, supplier_abn)",
	} {
		if !strings.Contains(sql, needle) {
			t.Fatalf("migration missing %s", needle)
		}
	}
	if strings.Contains(sql, "account_number") || strings.Contains(sql, "raw_bsb") {
		t.Fatal("migration stores a raw bank column")
	}
}

func TestBASMigration(t *testing.T) {
	b, err := os.ReadFile("../../migrations/004_bas.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(b))
	for _, needle := range []string{
		"create table if not exists sale",
		"create table if not exists capital_purchase",
		"create table if not exists payroll_line",
		"create table if not exists bas_workflow",
		"gst_basis",
	} {
		if !strings.Contains(sql, needle) {
			t.Fatalf("migration missing %s", needle)
		}
	}
}

func TestAppendOnlyMigration(t *testing.T) {
	b, err := os.ReadFile("../../migrations/002_append_only.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.ToLower(string(b))
	for _, needle := range []string{
		"before update or delete on provenance",
		"before update or delete on approval",
		"execute function forbid_mutation",
		"source_text",
		"staged_bill",
	} {
		if !strings.Contains(sql, needle) {
			t.Fatalf("migration missing %s", needle)
		}
	}
}

func TestPostgresRoundTrip(t *testing.T) {
	if os.Getenv("FACTORY_POSTGRES_TEST") == "" {
		t.Skip("set FACTORY_POSTGRES_TEST=1 and DATABASE_URL to run")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Fatal("DATABASE_URL is empty")
	}
	ctx := context.Background()
	pg, err := OpenPostgres(ctx, url, "../../migrations")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pg.Close)
	if _, err := pg.pool.Exec(ctx, `UPDATE provenance SET hash = hash`); err == nil {
		t.Fatal("provenance update was allowed")
	}
}
