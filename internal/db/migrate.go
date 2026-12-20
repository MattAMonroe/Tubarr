package db

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// Migrate applies any unapplied migrations from the embedded migrations
// directory, in lexical order, each inside its own transaction.
func Migrate(db *sqlx.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		name TEXT PRIMARY KEY,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	applied := map[string]bool{}
	rows, err := db.Query("SELECT name FROM schema_migrations")
	if err != nil {
		return fmt.Errorf("list migrations: %w", err)
	}
	names, err := fs.Glob(migrationFS, "migrations/*.sql")
	if err != nil {
		_ = rows.Close()
		return err
	}
	sort.Strings(names)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			_ = rows.Close()
			return err
		}
		applied[name] = true
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, name := range names {
		base := name[strings.LastIndex(name, "/")+1:]
		if applied[base] {
			continue
		}
		content, err := migrationFS.ReadFile(name)
		if err != nil {
			return fmt.Errorf("read migration %s: %w", base, err)
		}
		ctx := context.Background()
		tx, err := db.BeginTxx(ctx, nil)
		if err != nil {
			return err
		}
		for _, stmt := range splitStatements(string(content)) {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				_ = tx.Rollback()
				return fmt.Errorf("apply migration %s: %w", base, err)
			}
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO schema_migrations (name, applied_at) VALUES (?, ?)",
			base, time.Now().UTC().Format(time.RFC3339),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", base, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// NewID returns a fresh UUID string for primary keys. Text UUIDs keep the
// schema portable between SQLite and Postgres.
func NewID() string { return uuid.NewString() }

// splitStatements breaks a migration file into individual statements.
// Migrations are simple DDL; a semicolon is the delimiter. "--" comments
// run to end of line and are stripped before splitting.
func splitStatements(content string) []string {
	var (
		out  []string
		stmt strings.Builder
	)
	for i := 0; i < len(content); i++ {
		if i+1 < len(content) && content[i] == '-' && content[i+1] == '-' {
			for i < len(content) && content[i] != '\n' {
				i++
			}
			i--
			continue
		}
		if content[i] == ';' {
			if s := strings.TrimSpace(stmt.String()); s != "" {
				out = append(out, s)
			}
			stmt.Reset()
			continue
		}
		stmt.WriteByte(content[i])
	}
	if s := strings.TrimSpace(stmt.String()); s != "" {
		out = append(out, s)
	}
	return out
}
