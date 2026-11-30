package database

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestMigrationFiles(t *testing.T) {
	source, err := iofs.New(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	version, err := source.First()
	if err != nil || version != 1 {
		t.Fatal("expected initial migration version 1")
	}
	up, _, err := source.ReadUp(version)
	if err != nil {
		t.Fatal(err)
	}
	up.Close()
	down, _, err := source.ReadDown(version)
	if err != nil {
		t.Fatal(err)
	}
	down.Close()
}

func TestMigratorRejectsInvalidURL(t *testing.T) {
	for _, value := range []string{"", "https://localhost/db", "postgres:///db", "postgres://user:secret%zz@localhost/db"} {
		m, err := NewMigrator(value)
		if err == nil || m != nil {
			t.Fatal("expected URL validation error")
		}
		if err.Error() != "migrations: DATABASE_URL must be a PostgreSQL URL with a host" {
			t.Fatal("unexpected validation error or leaked credentials")
		}
	}
}

func TestMigratorProductionTLSEnforced(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("PGSSLMODE", "")

	for _, rawURL := range []string{
		"postgres://user:secret@localhost:5432/db",
		"postgres://user:secret@localhost:5432/db?sslmode=",
		"postgres://user:secret@localhost:5432/db?sslmode=disable",
		"postgres://user:secret@localhost:5432/db?sslmode=prefer",
		"postgres://user:secret@localhost:5432/db?sslmode=allow",
		"postgres://user:secret@host1.internal:5432,host2.internal:5432/db?sslmode=prefer",
	} {
		m, err := NewMigrator(rawURL)
		if m != nil || err == nil || !strings.Contains(err.Error(), "TLS is required in production") {
			t.Fatalf("expected TLS enforcement error for URL %q, got: %v", rawURL, err)
		}
		if strings.Contains(err.Error(), "secret") {
			t.Fatal("error leaked credentials")
		}
	}

	t.Run("passes TLS check with ssl=true alias", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PGSSLMODE", "")
		_, err := NewMigrator("postgres://user:secret@localhost:5432/db?ssl=true")
		if err != nil && strings.Contains(err.Error(), "TLS is required in production") {
			t.Fatalf("expected ssl=true alias to satisfy TLS check, got: %v", err)
		}
	})

	t.Run("passes TLS check with multi-host sslmode=require", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PGSSLMODE", "")
		_, err := NewMigrator("postgres://user:secret@host1.internal:5432,host2.internal:5432/db?sslmode=require")
		if err != nil && strings.Contains(err.Error(), "TLS is required in production") {
			t.Fatalf("expected multi-host sslmode=require to satisfy TLS check, got: %v", err)
		}
	})

	t.Run("passes TLS check when PGSSLMODE=require is set", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PGSSLMODE", "require")
		_, err := NewMigrator("postgres://user:secret@localhost:5432/db")
		if err != nil && strings.Contains(err.Error(), "TLS is required in production") {
			t.Fatalf("expected TLS check to pass, got: %v", err)
		}
	})

	t.Run("preserves PGSSLMODE=verify-full when query parameter is unset", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PGSSLMODE", "verify-full")
		dsn, err := buildMigrationDSN("postgres://user:secret@localhost:5432/db")
		if err != nil {
			t.Fatalf("expected verify-full to satisfy TLS check, got: %v", err)
		}
		if !strings.Contains(dsn, "sslmode=verify-full") {
			t.Fatalf("expected reconstructed DSN to preserve sslmode=verify-full, got %q", dsn)
		}
	})

	t.Run("preserves PGSSLMODE=verify-ca when query parameter is unset", func(t *testing.T) {
		t.Setenv("APP_ENV", "production")
		t.Setenv("PGSSLMODE", "verify-ca")
		dsn, err := buildMigrationDSN("postgres://user:secret@localhost:5432/db")
		if err != nil {
			t.Fatalf("expected verify-ca to satisfy TLS check, got: %v", err)
		}
		if !strings.Contains(dsn, "sslmode=verify-ca") {
			t.Fatalf("expected reconstructed DSN to preserve sslmode=verify-ca, got %q", dsn)
		}
	})
}

func TestMigrationsPostgres(t *testing.T) {
	databaseURL := os.Getenv("TEST_MIGRATION_DATABASE_URL")
	if databaseURL == "" {
		t.Skip("set TEST_MIGRATION_DATABASE_URL to enable live migration tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	admin, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		t.Fatal("cannot create integration test pool")
	}
	defer admin.Close()
	schema := fmt.Sprintf("migration_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal("cannot create isolated test schema")
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := admin.Exec(cleanupCtx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error("could not remove integration test schema")
		}
	}()
	u, err := url.Parse(databaseURL)
	if err != nil {
		t.Fatal("invalid integration database URL")
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	m, err := NewMigrator(u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Steps(1); err != nil {
		t.Fatal("initial migration failed")
	}
	db, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal("cannot create schema test pool")
	}
	defer db.Close()
	fixture := seedVersionOne(t, ctx, db)
	if err := m.Steps(5); err != nil {
		t.Fatal(err)
	}
	testCoreSchema(t, ctx, db, fixture)
	if err := m.Steps(3); err != nil {
		t.Fatalf("delivery, M-Pesa and location migrations failed: %v", err)
	}
	activePaymentID := insertID(t, ctx, db, `INSERT INTO payments(order_id,amount,status,provider,request_key,phone_number,callback_token_hash) VALUES($1,100,'processing','mpesa','pre-migration-active-attempt','254712345678',repeat('b',64)) RETURNING id`, fixture.order)
	if err := m.Up(); err != nil {
		t.Fatalf("core schema upgrade failed: %v", err)
	}
	var frozenRate int32
	if err := db.QueryRow(ctx, `SELECT commission_rate_bps FROM payments WHERE id=$1`, activePaymentID).Scan(&frozenRate); err != nil || frozenRate != 1000 {
		t.Fatal("migration did not freeze the rate for an active M-Pesa attempt", err)
	}
	version, dirty, err := m.Version()
	if err != nil || version != 10 || dirty {
		t.Fatal("expected clean version 10")
	}
	for _, table := range []string{"users", "sessions", "vendors", "vendor_documents", "products", "vendor_inventory", "addresses", "orders", "order_items", "payments", "deliveries", "reviews", "vendor_commission_rate_changes", "order_commissions", "settlements", "settlement_items", "schema_migrations"} {
		var exists bool
		if err := admin.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+"."+table).Scan(&exists); err != nil || !exists {
			t.Fatalf("expected table %s", table)
		}
	}
	var beforeCount int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+schema+".users").Scan(&beforeCount); err != nil {
		t.Fatal(err)
	}
	// The version-one fixtures must survive repeat-up unchanged.
	if err := m.Up(); !errors.Is(err, migrate.ErrNoChange) {
		t.Fatal("repeat up should report no change")
	}
	var count int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+schema+".users").Scan(&count); err != nil || count != beforeCount {
		t.Fatal("repeat up changed existing data")
	}
	var historicalCustomer, historicalVendor int64
	if err := db.QueryRow(ctx, "SELECT customer_id,vendor_id FROM deliveries WHERE order_id=$1", fixture.order).Scan(&historicalCustomer, &historicalVendor); err != nil || historicalCustomer != fixture.customer || historicalVendor != fixture.vendor {
		t.Fatal("delivery migration did not preserve and backfill historical delivery")
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("commissions rollback failed: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("M-Pesa rollback failed: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("order location snapshot rollback failed: %v", err)
	}
	// The downgrade must restore a working version-7 creation function, not leave
	// a function referring to the now-removed order snapshot columns.
	if _, err := db.Exec(ctx, "UPDATE vendors SET status='approved',is_active=TRUE WHERE id=$1", fixture.vendor); err != nil {
		t.Fatal(err)
	}
	rollbackAddress := insertID(t, ctx, db, "INSERT INTO addresses(user_id,address_line,city,latitude,longitude) VALUES($1,'Rollback street','Nairobi',-1.2,36.8) RETURNING id", fixture.customer)
	rollbackOrder := insertID(t, ctx, db, "INSERT INTO orders(customer_id,vendor_id,address_id,status,total,delivery_address) VALUES($1,$2,$3,'confirmed',100,'Rollback street') RETURNING id", fixture.customer, fixture.vendor, rollbackAddress)
	var restored bool
	if err := db.QueryRow(ctx, "SELECT dropoff_latitude=-1.2 AND dropoff_longitude=36.8 FROM deliveries WHERE order_id=$1", rollbackOrder).Scan(&restored); err != nil || !restored {
		t.Fatal("downgrade did not restore version-7 delivery creation", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("delivery management rollback failed: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("rider registration rollback failed: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("review version rollback failed: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("vendor onboarding rollback failed: %v", err)
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("email/OAuth rollback failed: %v", err)
	}
	if version, dirty, err := m.Version(); err != nil || version != 2 || dirty {
		t.Fatal("expected clean version 2 after identity rollback")
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("core rollback failed: %v", err)
	}
	if version, dirty, err := m.Version(); err != nil || version != 1 || dirty {
		t.Fatal("expected clean version 1 after core rollback")
	}
	var stock int
	if err := db.QueryRow(ctx, "SELECT stock FROM products WHERE id = $1", fixture.product).Scan(&stock); err != nil || stock != 7 {
		t.Fatal("core rollback did not restore product stock")
	}
	if err := m.Steps(-1); err != nil {
		t.Fatalf("initial rollback failed: %v", err)
	}
	if _, _, err := m.Version(); !errors.Is(err, migrate.ErrNilVersion) {
		t.Fatal("expected no applied version after rollback")
	}
	for _, table := range []string{"users", "vendors", "products", "orders", "order_items", "payments", "deliveries"} {
		var exists bool
		if err := admin.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", schema+"."+table).Scan(&exists); err != nil || exists {
			t.Fatalf("rollback did not remove %s", table)
		}
	}
	if err := m.Up(); err != nil {
		t.Fatal("reapply after rollback failed")
	}
}
