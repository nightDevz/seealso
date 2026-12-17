package main

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestAdminEmails(t *testing.T) {
	got, err := adminEmails(" Ana@Example.com, ben@example.com,,ana@example.com ", "")
	if err != nil || !slices.Equal(got, []string{"ana@example.com", "ben@example.com"}) {
		t.Errorf("got %v, %v", got, err)
	}
	if got, err := adminEmails("", ""); err != nil || len(got) != 0 {
		t.Errorf("empty: %v, %v", got, err)
	}
	for _, bad := range []string{"ana", "@example.com", "ana@", "Ana <ana@example.com>"} {
		if _, err := adminEmails(bad, ""); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if _, err := adminEmails("ana@other.com", "example.com"); err == nil {
		t.Error("an address outside the Google domain was accepted")
	}
	if _, err := adminEmails("ana@Example.com", "example.com"); err != nil {
		t.Error(err)
	}
}

func TestDatabaseURL(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"nothing set", nil, devDatabaseURL},
		{"url only", map[string]string{"SEEALSO_DATABASE_URL": "postgres://a:b@db:5433/x?sslmode=require"},
			"postgres://a:b@db:5433/x?sslmode=require"},
		{"password replaces the url's, and is escaped", map[string]string{
			"SEEALSO_DATABASE_URL":      "postgres://app:old@db.example.com:5432/docs?sslmode=require",
			"SEEALSO_DATABASE_PASSWORD": "p@ss/w+rd=:#?"},
			"postgres://app:p%40ss%2Fw+rd=%3A%23%3F@db.example.com:5432/docs?sslmode=require"},
		{"host and port replace the url's", map[string]string{
			"SEEALSO_DATABASE_URL":  "postgres://app@old:1111/docs",
			"SEEALSO_DATABASE_HOST": "new.example.com", "SEEALSO_DATABASE_PORT": "6543"},
			"postgres://app@new.example.com:6543/docs"},
		{"parts without a url", map[string]string{
			"SEEALSO_DATABASE_HOST": "mydb.rds.amazonaws.com", "SEEALSO_DATABASE_PASSWORD": "secret",
			"SEEALSO_DATABASE_SSLMODE": "require"},
			"postgres://seealso:secret@mydb.rds.amazonaws.com:5432/seealso?sslmode=require"},
		{"user and name", map[string]string{
			"SEEALSO_DATABASE_HOST": "h", "SEEALSO_DATABASE_USER": "docs_app", "SEEALSO_DATABASE_NAME": "seealso_prod"},
			"postgres://docs_app@h:5432/seealso_prod"},
		{"user keeps the url's password", map[string]string{
			"SEEALSO_DATABASE_URL": "postgres://a:b@h/x", "SEEALSO_DATABASE_USER": "c"},
			"postgres://c:b@h/x"},
		{"port keeps the url's host, ipv6 too", map[string]string{
			"SEEALSO_DATABASE_URL": "postgres://a@[::1]/x", "SEEALSO_DATABASE_PORT": "5544"},
			"postgres://a@[::1]:5544/x"},
	}
	for _, c := range cases {
		got, err := databaseURL(func(k string) string { return c.env[k] })
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for _, bad := range []map[string]string{
		{"SEEALSO_DATABASE_PORT": "abc"},
		{"SEEALSO_DATABASE_PORT": "70000"},
		{"SEEALSO_DATABASE_URL": "host=db user=a", "SEEALSO_DATABASE_PASSWORD": "x"},
	} {
		if got, err := databaseURL(func(k string) string { return bad[k] }); err == nil {
			t.Errorf("%v was accepted as %q", bad, got)
		}
	}
}

// The driver must read back exactly the password that was given.
func TestDatabasePasswordReachesDriver(t *testing.T) {
	pw := "p@ss/w+rd=:#? %"
	u, err := databaseURL(func(k string) string {
		return map[string]string{"SEEALSO_DATABASE_HOST": "h", "SEEALSO_DATABASE_PASSWORD": pw, "SEEALSO_DATABASE_SSLMODE": "disable"}[k]
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgconn.ParseConfig(u)
	if err != nil || cfg.Password != pw || cfg.Host != "h" || cfg.Port != 5432 || cfg.User != "seealso" || cfg.Database != "seealso" {
		t.Fatalf("%q: %+v %v", u, cfg, err)
	}
}
