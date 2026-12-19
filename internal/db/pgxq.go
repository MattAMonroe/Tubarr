package db

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/stdlib"
)

// pgxq is the pgx stdlib driver with ? placeholders rewritten to $n. The
// application queries in SQLite ? style everywhere; pgx requires Postgres
// $n placeholders, so this wrapper translates at the driver boundary.
const pgxqDriverName = "pgxq"

func init() { sql.Register(pgxqDriverName, pgxqDriver{}) }

type pgxqDriver struct{}

func (pgxqDriver) Open(name string) (driver.Conn, error) {
	c, err := stdlib.GetDefaultDriver().Open(name)
	if err != nil {
		return nil, err
	}
	return &pgxqConn{Conn: c}, nil
}

// pgxqConn embeds the underlying connection so optional interfaces
// (BeginTx, CheckNamedValue, ResetSession, ...) delegate untouched. Only
// the query-bearing methods are overridden to rewrite placeholders.
type pgxqConn struct {
	driver.Conn
}

func (c *pgxqConn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(rewritePlaceholders(query))
}

func (c *pgxqConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	pc, ok := c.Conn.(driver.ConnPrepareContext)
	if !ok {
		return c.Conn.Prepare(rewritePlaceholders(query))
	}
	return pc.PrepareContext(ctx, rewritePlaceholders(query))
}

func (c *pgxqConn) QueryContext(ctx context.Context, query string,
	args []driver.NamedValue,
) (driver.Rows, error) {
	qc, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return qc.QueryContext(ctx, rewritePlaceholders(query), args)
}

func (c *pgxqConn) ExecContext(ctx context.Context, query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	ec, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	return ec.ExecContext(ctx, rewritePlaceholders(query), args)
}

// rewritePlaceholders converts ? placeholders to $n, numbered in order of
// appearance. Single-quoted strings, double-quoted identifiers, line and
// block comments pass through untouched. Dollar-quoted strings are not
// handled; the application never emits them.
func rewritePlaceholders(query string) string {
	if !strings.Contains(query, "?") {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 8)
	n := 0
	for i := 0; i < len(query); {
		switch query[i] {
		case '\'', '"':
			j := skipQuoted(query, i)
			b.WriteString(query[i:j])
			i = j
		case '-':
			if i+1 < len(query) && query[i+1] == '-' {
				j := strings.IndexByte(query[i:], '\n')
				if j < 0 {
					b.WriteString(query[i:])
					i = len(query)
				} else {
					b.WriteString(query[i : i+j+1])
					i += j + 1
				}
				continue
			}
			b.WriteByte(query[i])
			i++
		case '/':
			if i+1 < len(query) && query[i+1] == '*' {
				j := strings.Index(query[i+2:], "*/")
				if j < 0 {
					b.WriteString(query[i:])
					i = len(query)
				} else {
					b.WriteString(query[i : i+2+j+2])
					i += 2 + j + 2
				}
				continue
			}
			b.WriteByte(query[i])
			i++
		case '?':
			n++
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(n))
			i++
		default:
			b.WriteByte(query[i])
			i++
		}
	}
	return b.String()
}

// skipQuoted returns the index just past the quoted run starting at query[i]
// (' or "). Doubled quotes inside the run are treated as escapes.
func skipQuoted(query string, i int) int {
	q := query[i]
	for j := i + 1; j < len(query); j++ {
		if query[j] != q {
			continue
		}
		if j+1 < len(query) && query[j+1] == q {
			j++ // doubled quote: keep scanning
			continue
		}
		return j + 1
	}
	return len(query)
}
