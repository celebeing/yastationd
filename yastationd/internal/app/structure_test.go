package app

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"sort"
	"strings"
	"testing"
)

// The package's shape, kept from growing back (docs/code-structure.md). App was once every
// subsystem's state and every function's receiver; these budgets are what it is now, and they
// only go down. A change that needs more room than a budget gives is a sign to put the new thing
// where the guide says (a type of its own, a package of its own), not to raise the number. When a
// number is lowered by a clean-up, lower the budget with it.
const (
	budgetAppFields  = 67  // fields of the App struct
	budgetAppMethods = 390 // methods with an App receiver, in non-test files
	budgetFileLines  = 750 // the longest non-test file
	budgetFuncLines  = 185 // the longest function
)

func TestStructureBudgets(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	type sized struct {
		name  string
		lines int
	}
	var files, funcs []sized
	fields, methods := 0, 0
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			files = append(files, sized{name, fset.Position(f.End()).Line})
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					n := fset.Position(d.End()).Line - fset.Position(d.Pos()).Line + 1
					funcs = append(funcs, sized{name + ": " + d.Name.Name, n})
					if d.Recv != nil && len(d.Recv.List) == 1 {
						if star, ok := d.Recv.List[0].Type.(*ast.StarExpr); ok {
							if id, ok := star.X.(*ast.Ident); ok && id.Name == "App" {
								methods++
							}
						}
					}
				case *ast.GenDecl:
					for _, spec := range d.Specs {
						ts, ok := spec.(*ast.TypeSpec)
						if !ok || ts.Name.Name != "App" {
							continue
						}
						for _, fl := range ts.Type.(*ast.StructType).Fields.List {
							fields += max(len(fl.Names), 1)
						}
					}
				}
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].lines > files[j].lines })
	sort.Slice(funcs, func(i, j int) bool { return funcs[i].lines > funcs[j].lines })
	const guide = "see docs/code-structure.md: a new subsystem is a type of its own (or a package), not more of App"
	check := func(what string, got, budget int, detail string) {
		if got > budget {
			t.Errorf("%s: %d, the budget is %d%s; %s", what, got, budget, detail, guide)
		}
	}
	check("fields of App", fields, budgetAppFields, "")
	check("methods on App", methods, budgetAppMethods, "")
	check("the longest file", files[0].lines, budgetFileLines, fmt.Sprintf(" (%s)", files[0].name))
	check("the longest function", funcs[0].lines, budgetFuncLines, fmt.Sprintf(" (%s)", funcs[0].name))
	t.Logf("App: %d fields, %d methods; longest file %s (%d lines); longest function %s (%d lines)",
		fields, methods, files[0].name, files[0].lines, funcs[0].name, funcs[0].lines)
}
