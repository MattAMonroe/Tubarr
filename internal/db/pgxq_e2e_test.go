package db_test

import (
	"os"
	"testing"

	"github.com/psyonixmonroe/tubarr/internal/db"
)

// TestPostgresE2E exercises the real Postgres path (pgxq driver with ? ->
// $n rewriting) against a live server. Skipped unless TUBARR_POSTGRES_DSN
// is set, e.g.:
//
//	docker run -d --rm -e POSTGRES_PASSWORD=test -p 55432:5432 postgres:16-alpine
//	TUBARR_POSTGRES_DSN=postgres://postgres:test@localhost:55432/tubarr?sslmode=disable go test ./internal/db/
func TestPostgresE2E(t *testing.T) {
	dsn := os.Getenv("TUBARR_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("TUBARR_POSTGRES_DSN not set")
	}

	database, err := db.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}
	// Migrate again: second run must be a no-op (idempotent).
	if err := db.Migrate(database); err != nil {
		t.Fatal(err)
	}

	// Insert with ? placeholders (rewritten to $n by the driver).
	if _, err := database.Exec(
		`INSERT INTO users (id, username, password_hash, role, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		"u1", "admin", "hash", "admin", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}

	var username string
	err = database.QueryRow(
		`SELECT username FROM users WHERE id = ?`, "u1").Scan(&username)
	if err != nil {
		t.Fatal(err)
	}
	if username != "admin" {
		t.Errorf("username = %q, want admin", username)
	}

	// Case-insensitive ordering via lower(), as the channels list uses.
	for _, name := range []string{"beta", "Alpha", "charlie"} {
		if _, err := database.Exec(
			`INSERT INTO channels (id, name, url, owner_id, created_at)
			 VALUES (?, ?, ?, ?, ?)`,
			"c-"+name, name, "https://youtube.com/"+name, "u1",
			"2026-01-01T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	rows, err := database.Query(
		`SELECT name FROM channels ORDER BY lower(name) LIMIT ? OFFSET ?`, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	if len(names) != 2 || names[0] != "beta" || names[1] != "charlie" {
		t.Errorf("ordered names = %v, want [beta charlie]", names)
	}

	// LIKE with a ? placeholder (title search).
	var count int
	err = database.QueryRow(
		`SELECT COUNT(*) FROM channels WHERE name LIKE ?`, "%eta%").Scan(&count)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Errorf("LIKE count = %d, want 1", count)
	}

	// A question mark inside a string literal must survive rewriting.
	if _, err := database.Exec(
		`INSERT INTO channels (id, name, url, owner_id, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		"c-q", "100%? done", "https://youtube.com/q", "u1",
		"2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	var stored string
	err = database.QueryRow(`SELECT name FROM channels WHERE id = ?`, "c-q").
		Scan(&stored)
	if err != nil {
		t.Fatal(err)
	}
	if stored != "100%? done" {
		t.Errorf("stored = %q, want %q", stored, "100%? done")
	}
}
