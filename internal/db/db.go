package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jmoiron/sqlx"

	_ "github.com/jackc/pgx/v5/stdlib" // postgres driver, registers as "pgx"
	_ "modernc.org/sqlite"             // sqlite driver, registers as "sqlite"
)

// Open connects to the configured database. For sqlite the DSN is a file
// path; the parent directory is created if missing.
func Open(driver, dsn string) (*sqlx.DB, error) {
	var (
		sqlDB *sql.DB
		err   error
	)
	switch driver {
	case "sqlite":
		if err = os.MkdirAll(filepath.Dir(dsn), 0o755); err != nil {
			return nil, fmt.Errorf("create sqlite dir: %w", err)
		}
		// WAL + busy timeout + foreign keys via DSN pragmas.
		dsn += "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
		sqlDB, err = sql.Open("sqlite", dsn)
	case "postgres":
		sqlDB, err = sql.Open("pgx", dsn)
	default:
		return nil, fmt.Errorf("unknown driver %q", driver)
	}
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}

	db := sqlx.NewDb(sqlDB, driver)
	if driver == "sqlite" {
		// Serialize writes; queries are short.
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(10)
	}
	db.SetConnMaxIdleTime(0)

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return db, nil
}
