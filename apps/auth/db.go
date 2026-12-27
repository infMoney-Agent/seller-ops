package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

func normalizeMySQLDSN(raw string) (string, error) {
	dsn := strings.TrimSpace(raw)
	if dsn == "" {
		return "", fmt.Errorf("empty database URL")
	}
	if strings.HasPrefix(dsn, "mysql://") {
		u, err := url.Parse(dsn)
		if err != nil {
			return "", fmt.Errorf("parse mysql url: %w", err)
		}
		cfg := mysql.NewConfig()
		cfg.Net = "tcp"
		cfg.Addr = u.Host
		if !strings.Contains(cfg.Addr, ":") {
			cfg.Addr += ":3306"
		}
		if u.User != nil {
			cfg.User = u.User.Username()
			if pass, ok := u.User.Password(); ok {
				cfg.Passwd = pass
			}
		}
		cfg.DBName = strings.TrimPrefix(u.Path, "/")
		cfg.Params = map[string]string{}
		for key, values := range u.Query() {
			if len(values) > 0 {
				cfg.Params[key] = values[len(values)-1]
			}
		}
		applyMySQLDefaults(cfg)
		return cfg.FormatDSN(), nil
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return "", fmt.Errorf("parse mysql dsn: %w", err)
	}
	applyMySQLDefaults(cfg)
	return cfg.FormatDSN(), nil
}

func applyMySQLDefaults(cfg *mysql.Config) {
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.MultiStatements = false
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	if _, ok := cfg.Params["charset"]; !ok {
		cfg.Params["charset"] = "utf8mb4"
	}
	cfg.Params["time_zone"] = "'+00:00'"
}

func openDB(ctx context.Context, rawDSN string) (*sql.DB, error) {
	dsn, err := normalizeMySQLDSN(rawDSN)
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func execSchema(ctx context.Context, db *sql.DB, ddl string) error {
	for _, stmt := range strings.Split(ddl, ";") {
		trimmed := strings.TrimSpace(stmt)
		if trimmed == "" {
			continue
		}
		if _, err := db.ExecContext(ctx, trimmed); err != nil {
			return err
		}
	}
	return ensureSchemaIndexes(ctx, db)
}

func ensureSchemaIndexes(ctx context.Context, db *sql.DB) error {
	var exists int
	err := db.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM information_schema.STATISTICS WHERE TABLE_SCHEMA = DATABASE() AND TABLE_NAME = 'sessions' AND INDEX_NAME = 'sessions_expires_idx'`,
	).Scan(&exists)
	if err != nil {
		return err
	}
	if exists == 0 {
		if _, err := db.ExecContext(ctx, `ALTER TABLE sessions ADD INDEX sessions_expires_idx (expires_at)`); err != nil {
			return err
		}
	}
	return nil
}
