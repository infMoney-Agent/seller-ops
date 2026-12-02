package screening

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestDDDLayerBoundaries enforces strict dependency direction across the unified
// top-level DDD layers (internal/domain, internal/application,
// internal/infrastructure, internal/interfaces).
func TestDDDLayerBoundaries(t *testing.T) {
	internalRoot := filepath.Join("..")

	type layerRule struct {
		relDir    string
		forbidden []string
	}
	rules := []layerRule{
		{
			relDir: filepath.Join("domain", "screening"),
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/application/",
				"seller-ops/backend/internal/infrastructure/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("domain", "research"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/application/",
				"seller-ops/backend/internal/infrastructure/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("application", "screening"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("application", "research"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "screening"),
			forbidden: []string{
				"net/http",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "research"),
			forbidden: []string{
				"net/http",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("interfaces", "screening"),
			forbidden: []string{
				"gorm.io/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
			},
		},
		{
			relDir: filepath.Join("interfaces", "research"),
			forbidden: []string{
				"gorm.io/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
			},
		},
	}

	fset := token.NewFileSet()
	for _, rule := range rules {
		dir := filepath.Join(internalRoot, rule.relDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			fullPath := filepath.Join(dir, entry.Name())
			file, err := parser.ParseFile(fset, fullPath, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatalf("parse %s: %v", fullPath, err)
			}
			for _, imp := range file.Imports {
				impPath := strings.Trim(imp.Path.Value, `"`)
				for _, bad := range rule.forbidden {
					if impPath == bad || (strings.HasSuffix(bad, "/") && strings.HasPrefix(impPath, bad)) {
						t.Errorf("DDD boundary violation in %s: layer %q must not import %q", fullPath, rule.relDir, impPath)
					}
				}
			}
		}
	}
}
