package db

import "testing"

func TestRewritePlaceholders(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "single placeholder",
			in:   "SELECT * FROM users WHERE username = ?",
			want: "SELECT * FROM users WHERE username = $1",
		},
		{
			name: "multiple placeholders numbered in order",
			in:   "INSERT INTO t (a, b, c) VALUES (?, ?, ?)",
			want: "INSERT INTO t (a, b, c) VALUES ($1, $2, $3)",
		},
		{
			name: "question mark inside single-quoted string untouched",
			in:   "SELECT * FROM t WHERE name = '?' AND id = ?",
			want: "SELECT * FROM t WHERE name = '?' AND id = $1",
		},
		{
			name: "doubled quote escape inside string",
			in:   "SELECT * FROM t WHERE name = 'it''s ?' AND id = ?",
			want: "SELECT * FROM t WHERE name = 'it''s ?' AND id = $1",
		},
		{
			name: "question mark inside double-quoted identifier untouched",
			in:   `SELECT "weird?col" FROM t WHERE id = ?`,
			want: `SELECT "weird?col" FROM t WHERE id = $1`,
		},
		{
			name: "question mark in line comment untouched",
			in:   "SELECT 1 -- what?\nWHERE id = ?",
			want: "SELECT 1 -- what?\nWHERE id = $1",
		},
		{
			name: "question mark in block comment untouched",
			in:   "SELECT /* why? */ 1 WHERE id = ?",
			want: "SELECT /* why? */ 1 WHERE id = $1",
		},
		{
			name: "no placeholders returns input unchanged",
			in:   "SELECT * FROM users",
			want: "SELECT * FROM users",
		},
		{
			name: "unterminated quote does not panic",
			in:   "SELECT 'abc",
			want: "SELECT 'abc",
		},
		{
			name: "unterminated block comment does not panic",
			in:   "SELECT /* abc",
			want: "SELECT /* abc",
		},
		{
			name: "empty string",
			in:   "",
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := rewritePlaceholders(tt.in); got != tt.want {
				t.Errorf("rewritePlaceholders(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}
