package rpcerror

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"strings"
	"testing"
)

func TestHandlerErrorsCarryDetails(t *testing.T) {
	source := os.DirFS("..")
	for _, dir := range []string{"services", "server"} {
		err := fs.WalkDir(source, dir, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			body, err := fs.ReadFile(source, path)
			if err != nil {
				return err
			}
			positions := token.NewFileSet()
			file, err := parser.ParseFile(positions, path, body, 0)
			if err != nil {
				return err
			}
			for node := range ast.Preorder(file) {
				call, ok := node.(*ast.CallExpr)
				if !ok || !isConnectNewError(call.Fun) {
					continue
				}
				if code, ok := call.Args[0].(*ast.SelectorExpr); ok {
					switch code.Sel.Name {
					case "CodeInternal", "CodeUnknown", "CodeCanceled", "CodeDeadlineExceeded":
						continue
					}
				}
				t.Errorf("%s: use rpcerror.New for errors the client should localize", positions.Position(call.Pos()))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func isConnectNewError(fn ast.Expr) bool {
	selector, ok := fn.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "NewError" {
		return false
	}
	pkg, ok := selector.X.(*ast.Ident)
	return ok && pkg.Name == "connect"
}
