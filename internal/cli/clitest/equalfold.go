package clitest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// CheckNoEqualFold fails t on any strings.EqualFold call in the non-test files
// of the current directory (a test's package) outside allowed, and on an
// allowed entry that no longer calls it. allowed maps the enclosing function
// (Type.method for a method) to why its call is not a SQL Server name
// comparison, which docs/db-rules.md says compares under the scope's collation,
// never case-blind.
func CheckNoEqualFold(t *testing.T, allowed map[string]string) {
	t.Helper()
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("listing the package: %v", err)
	}
	fset := token.NewFileSet()
	used := map[string]bool{}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parsing %s: %v", name, err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			key := funcKey(fn)
			ast.Inspect(fn, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "EqualFold" {
					return true
				}
				if pkg, ok := sel.X.(*ast.Ident); !ok || pkg.Name != "strings" {
					return true
				}
				if _, ok := allowed[key]; ok {
					used[key] = true
					return true
				}
				t.Errorf("%s: %s calls strings.EqualFold: compare a SQL Server name with gosmo.SameName under "+
					"the scope's collation (docs/db-rules.md), or add %s to the allowlist with why it is not one",
					fset.Position(call.Pos()), key, key)
				return true
			})
		}
	}
	for key := range allowed {
		if !used[key] {
			t.Errorf("allowlist: %s no longer calls strings.EqualFold: remove the entry", key)
		}
	}
}

// funcKey is fn's name, Type.name for a method.
func funcKey(fn *ast.FuncDecl) string {
	if fn.Recv == nil || len(fn.Recv.List) == 0 {
		return fn.Name.Name
	}
	typ := fn.Recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name + "." + fn.Name.Name
	}
	return fn.Name.Name
}
