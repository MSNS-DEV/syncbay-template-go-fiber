// Package testdb gives integration tests an isolated, freshly migrated PostgreSQL schema.
// Tests using it are behind the "integration" build tag and need TEST_DATABASE_URL.
package testdb

import (
	"context"
	"io"
	"log/slog"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
)

// Quiet is a logger that discards everything.
var Quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// URL returns TEST_DATABASE_URL with search_path set to schema, or skips the test.
func URL(t testing.TB, schema string) string {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("TEST_DATABASE_URL: %v", err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

// Fresh drops and recreates schema, connects with search_path=schema and runs the migrations.
func Fresh(t testing.TB, schema string) *store.Store {
	t.Helper()
	ctx := context.Background()
	dsn := URL(t, schema)
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	id := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "DROP SCHEMA IF EXISTS "+id+" CASCADE; CREATE SCHEMA "+id); err != nil {
		t.Fatalf("reset schema: %v", err)
	}
	_ = conn.Close(ctx)
	pool, err := store.Connect(ctx, dsn, 5)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := store.Migrate(ctx, pool, Quiet); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return &store.Store{Pool: pool}
}

// Pool opens an extra pool on schema (for tests that need to close it).
func Pool(t testing.TB, schema string) *pgxpool.Pool {
	t.Helper()
	pool, err := store.Connect(context.Background(), URL(t, schema), 2)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}
