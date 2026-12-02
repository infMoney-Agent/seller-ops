package main

import (
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestNormalizeMySQLDSN(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		addr   string
		user   string
		pass   string
		dbName string
	}{
		{
			name:   "mysql url",
			input:  "mysql://seller_app:secret@db:3306/seller_ops?charset=utf8mb4",
			addr:   "db:3306",
			user:   "seller_app",
			pass:   "secret",
			dbName: "seller_ops",
		},
		{
			name:   "mysql url default port",
			input:  "mysql://seller_app:secret@db/seller_ops",
			addr:   "db:3306",
			user:   "seller_app",
			pass:   "secret",
			dbName: "seller_ops",
		},
		{
			name:   "go mysql dsn",
			input:  "seller_app:secret@tcp(127.0.0.1:3306)/seller_ops?charset=utf8mb4&parseTime=true",
			addr:   "127.0.0.1:3306",
			user:   "seller_app",
			pass:   "secret",
			dbName: "seller_ops",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			normalized, err := normalizeMySQLDSN(tc.input)
			if err != nil {
				t.Fatalf("normalizeMySQLDSN(%q): %v", tc.input, err)
			}
			cfg, err := mysql.ParseDSN(normalized)
			if err != nil {
				t.Fatalf("ParseDSN(%q): %v", normalized, err)
			}
			if cfg.Addr != tc.addr || cfg.User != tc.user || cfg.Passwd != tc.pass || cfg.DBName != tc.dbName {
				t.Fatalf("unexpected config: %+v", cfg)
			}
			if !cfg.ParseTime || cfg.Loc != time.UTC || cfg.MultiStatements {
				t.Fatalf("unexpected defaults: parseTime=%v loc=%v multi=%v", cfg.ParseTime, cfg.Loc, cfg.MultiStatements)
			}
			if cfg.Params["time_zone"] != "'+00:00'" {
				t.Fatalf("expected UTC time_zone param, got %q", cfg.Params["time_zone"])
			}
		})
	}
}
