package screening

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDDDLayerBoundaries enforces strict dependency direction across all four
// DDD layers of internal/screening (and internal/screening/research).
func TestDDDLayerBoundaries(t *testing.T) {
	type layerRule struct {
		dir       string
		forbidden []string
	}
	rules := []layerRule{
		{
			dir: "domain",
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/screening/application",
				"seller-ops/backend/internal/screening/infrastructure",
				"seller-ops/backend/internal/screening/interfaces",
			},
		},
		{
			dir: "application",
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/screening/infrastructure",
				"seller-ops/backend/internal/screening/interfaces",
			},
		},
		{
			dir: "infrastructure",
			forbidden: []string{
				"net/http",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/screening/interfaces",
			},
		},
		{
			dir: "interfaces",
			forbidden: []string{
				"gorm.io/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/screening/infrastructure",
				"seller-ops/backend/internal/screening/research/infrastructure",
			},
		},
		{
			dir: filepath.Join("research", "domain"),
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/screening/research/application",
				"seller-ops/backend/internal/screening/research/infrastructure",
				"seller-ops/backend/internal/screening/research/interfaces",
			},
		},
		{
			dir: filepath.Join("research", "application"),
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/screening/research/infrastructure",
				"seller-ops/backend/internal/screening/research/interfaces",
			},
		},
	}

	fset := token.NewFileSet()
	for _, rule := range rules {
		entries, err := os.ReadDir(rule.dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", rule.dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			fullPath := filepath.Join(rule.dir, entry.Name())
			file, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}
			for _, imp := range file.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				for _, bad := range rule.forbidden {
					if impPath == bad || (strings.HasSuffix(bad, "/") && strings.HasPrefix(impPath, bad)) {
						t.Errorf("DDD boundary violation in %s: layer %q must not import %q", fullPath, rule.dir, impPath)
					}
				}
			}
		}
	}
}
