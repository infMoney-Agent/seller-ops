package main

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// parseMySQLScriptWithDelimiter splits a MySQL SQL script honoring `DELIMITER` directives.
func parseMySQLScriptWithDelimiter(script string) []string {
	delimiter := ";"
	var statements []string
	var buf strings.Builder
	for _, rawLine := range strings.Split(script, "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(trimmed), "DELIMITER ") {
			delimiter = strings.TrimSpace(trimmed[len("DELIMITER "):])
			continue
		}
		buf.WriteString(rawLine)
		buf.WriteByte('\n')
		current := strings.TrimSpace(buf.String())
		if strings.HasSuffix(current, delimiter) {
			stmt := strings.TrimSpace(strings.TrimSuffix(current, delimiter))
			if stmt != "" {
				statements = append(statements, stmt)
			}
			buf.Reset()
		}
	}
	if rest := strings.TrimSpace(buf.String()); rest != "" {
		statements = append(statements, rest)
	}
	return statements
}

func TestCasdoorGlobalUsernamesMySQL(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL must point to an empty, disposable MySQL database")
	}
	ctx := context.Background()
	db, err := openDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Create a minimal Casdoor-compatible `user` table in the disposable test DB.
	if _, err := db.ExecContext(ctx, "DROP TABLE IF EXISTS `user`"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.ExecContext(context.Background(), "DROP TABLE IF EXISTS `user`")
	})
	if _, err := db.ExecContext(ctx, `CREATE TABLE `+"`user`"+` (
		owner VARCHAR(100) NOT NULL,
		name VARCHAR(100) NOT NULL,
		display_name VARCHAR(100) NOT NULL DEFAULT '',
		PRIMARY KEY (owner, name)
	) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci`); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join("casdoor", "global-usernames.mysql.sql"))
	if err != nil {
		t.Fatal(err)
	}
	stmts := parseMySQLScriptWithDelimiter(string(raw))
	if len(stmts) == 0 {
		t.Fatal("global-usernames.mysql.sql produced no statements")
	}

	applyScript := func() {
		t.Helper()
		// Use a single connection so session variables (@has_col, @sql_col, PREPARE) share state.
		conn, err := db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		for _, stmt := range stmts {
			if _, err := conn.ExecContext(ctx, stmt); err != nil {
				t.Fatalf("exec %q: %v", stmt, err)
			}
		}
	}

	// Apply twice to verify idempotency.
	applyScript()
	applyScript()

	// Verify unique index exists with a non-NULL column name (XORM Sync2 safe).
	var colName sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT column_name FROM information_schema.statistics
		WHERE table_schema = DATABASE() AND table_name = 'user' AND index_name = 'seller_ops_user_name_unique'`).Scan(&colName); err != nil {
		t.Fatalf("expected seller_ops_user_name_unique index: %v", err)
	}
	if !colName.Valid || colName.String != "seller_ops_norm_name" {
		t.Fatalf("expected non-null column_name seller_ops_norm_name, got %+v", colName)
	}

	if _, err := db.ExecContext(ctx, "INSERT INTO `user`(owner, name, display_name) VALUES('org_a', 'Alice', 'Alice A')"); err != nil {
		t.Fatalf("insert initial user: %v", err)
	}
	// Cross-organization duplicate (case-insensitive & trimmed) must fail.
	for _, dup := range []string{"alice", "ALICE", "  Alice  "} {
		if _, err := db.ExecContext(ctx, "INSERT INTO `user`(owner, name, display_name) VALUES('org_b', ?, 'Dup')", dup); err == nil {
			t.Fatalf("expected duplicate cross-org username %q to be rejected", dup)
		} else if !strings.Contains(err.Error(), "该账号已被使用") {
			t.Fatalf("unexpected error for duplicate %q: %v", dup, err)
		}
	}
	// Distinct username in another organization succeeds.
	if _, err := db.ExecContext(ctx, "INSERT INTO `user`(owner, name, display_name) VALUES('org_b', 'bob', 'Bob B')"); err != nil {
		t.Fatalf("insert distinct user: %v", err)
	}
	// Updating non-name column succeeds.
	if _, err := db.ExecContext(ctx, "UPDATE `user` SET display_name='Bob Updated' WHERE owner='org_b' AND name='bob'"); err != nil {
		t.Fatalf("update display_name: %v", err)
	}
	// Renaming to an existing username in another org must fail.
	if _, err := db.ExecContext(ctx, "UPDATE `user` SET name='  alice ' WHERE owner='org_b' AND name='bob'"); err == nil {
		t.Fatal("expected duplicate rename across orgs to be rejected")
	} else if !strings.Contains(err.Error(), "该账号已被使用") {
		t.Fatalf("unexpected error for duplicate rename: %v", err)
	}
}
