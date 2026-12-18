package screening

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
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
			relDir: filepath.Join("domain", "selection", "screening"),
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
			relDir: filepath.Join("domain", "selection", "research"),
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
			relDir: filepath.Join("domain", "translate"),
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
			relDir: filepath.Join("domain", "amazon"),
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
			relDir: filepath.Join("domain", "llm"),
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
			relDir: filepath.Join("domain", "operations"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"github.com/redis/",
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
			relDir: filepath.Join("domain", "marketdata"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"github.com/redis/",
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
			relDir: filepath.Join("application", "selection", "screening"),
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
			relDir: filepath.Join("application", "selection", "research"),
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
			relDir: filepath.Join("application", "operations"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"github.com/redis/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("application", "marketdata"),
			forbidden: []string{
				"net/http",
				"net/url",
				"gorm.io/",
				"github.com/redis/",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "selection", "screening"),
			forbidden: []string{
				"net/http",
				"connectrpc.com/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "selection", "research"),
			forbidden: []string{
				"net/http",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "operations"),
			forbidden: []string{
				"gorm.io/",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "marketdata"),
			forbidden: []string{
				"net/http",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "acl", "amazon"),
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "acl", "sellersprite"),
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "acl", "translate"),
			forbidden: []string{
				"gorm.io/",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "acl", "spreadsheet"),
			forbidden: []string{
				"net/http",
				"gorm.io/",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("infrastructure", "acl", "llm"),
			forbidden: []string{
				"gorm.io/",
				"connectrpc.com/",
				"github.com/chromedp/",
				"seller-ops/contracts/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/interfaces/",
			},
		},
		{
			relDir: filepath.Join("interfaces", "selection", "screening"),
			forbidden: []string{
				"gorm.io/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
			},
		},
		{
			relDir: filepath.Join("interfaces", "selection", "research"),
			forbidden: []string{
				"gorm.io/",
				"seller-ops/backend/internal/model",
				"seller-ops/backend/internal/storage/",
				"seller-ops/backend/internal/infrastructure/",
			},
		},
		{
			relDir: filepath.Join("interfaces", "operations"),
			forbidden: []string{
				"gorm.io/",
				"github.com/redis/",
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

func containsChinese(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// TestFuncChineseDocComments 校验 DDD 四层及初筛组合根下所有非测试 Go 函数均包含中文文档注释。
func TestFuncChineseDocComments(t *testing.T) {
	internalRoot := filepath.Join("..")
	dirs := []string{
		"domain",
		"application",
		"infrastructure",
		"interfaces",
		"screening",
	}

	fset := token.NewFileSet()
	for _, relDir := range dirs {
		root := filepath.Join(internalRoot, relDir)
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, ".pb.go") {
				return nil
			}
			file, perr := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if perr != nil {
				t.Errorf("parse %s: %v", path, perr)
				return nil
			}
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok {
					continue
				}
				if fn.Doc == nil || !containsChinese(fn.Doc.Text()) {
					pos := fset.Position(fn.Pos())
					t.Errorf("missing Chinese doc comment on func %s (%s:%d)", fn.Name.Name, pos.Filename, pos.Line)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", root, err)
		}
	}
}

// TestNoServerSideChromedp 确保后端非测试代码不再引入 chromedp 无头浏览器爬虫依赖。
func TestNoServerSideChromedp(t *testing.T) {
	backendRoot := filepath.Join("..", "..")
	fset := token.NewFileSet()
	err := filepath.WalkDir(backendRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		file, perr := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if perr != nil {
			t.Errorf("parse %s: %v", path, perr)
			return nil
		}
		for _, imp := range file.Imports {
			impPath := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(impPath, "github.com/chromedp/") {
				t.Errorf("server-side chromedp import forbidden in %s: %s", path, impPath)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk backend root: %v", err)
	}
}
