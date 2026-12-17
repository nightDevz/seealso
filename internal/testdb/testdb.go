// Package testdb gives each test its own empty database.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"see-also/internal/store"
)

const defaultURL = "postgres://seealso:seealso-dev-only@127.0.0.1:55490/seealso?sslmode=disable"

// New creates a fresh database, migrates it and drops it when the test ends.
// The test is skipped if no database server is reachable.
func New(t *testing.T) *store.Store {
	t.Helper()
	base := os.Getenv("SEEALSO_TEST_DATABASE_URL")
	if base == "" {
		base = defaultURL
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Skipf("no test database (start one with `docker compose up -d`): %v", err)
	}
	suffix := make([]byte, 6)
	rand.Read(suffix)
	name := "seealso_test_" + hex.EncodeToString(suffix)
	if _, err := admin.Exec(ctx, "create database "+name); err != nil {
		admin.Close(ctx)
		t.Fatal(err)
	}
	u, _ := url.Parse(base)
	u.Path = "/" + name
	st, err := store.Open(ctx, u.String())
	if err != nil {
		admin.Exec(ctx, "drop database "+name)
		admin.Close(ctx)
		t.Fatal(err)
	}
	t.Cleanup(func() {
		st.Close()
		admin.Exec(ctx, "drop database "+name+" with (force)")
		admin.Close(ctx)
	})
	return st
}
