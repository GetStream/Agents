package apierr

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// codeUse is one failure in the router source that names both its type and its code.
type codeUse struct {
	position  string
	errorType string
	code      string
}

// A 404 tells the caller that the resource does not exist. Another code on a 404 makes the
// caller read two codes for one case.
func (s *APIErrSuite) TestA404HasNoCodeButNotFound() {
	uses := s.codeUses()

	var found []string
	for _, use := range uses {
		if use.errorType == "NotFound" && use.code != "not_found" {
			found = append(found, use.position+" "+use.code)
		}
	}
	slices.Sort(found)
	s.Empty(found, "a 404 has only the code not_found: use not_configured (400) for a feature that is off, or a 409 for a wrong state")
}

// A client selects what to do by the code. The same code with two statuses gives the client two answers for one case.
func (s *APIErrSuite) TestACodeHasOneType() {
	uses := s.codeUses()

	types := map[string]map[string][]string{}
	for _, use := range uses {
		if types[use.code] == nil {
			types[use.code] = map[string][]string{}
		}
		types[use.code][use.errorType] = append(types[use.code][use.errorType], use.position+" "+use.errorType)
	}
	var found []string
	for code, positions := range types {
		if len(positions) > 1 {
			var all []string
			for _, each := range positions {
				all = append(all, each...)
			}
			slices.Sort(all)
			found = append(found, code+": "+strings.Join(all, ", "))
		}
	}
	slices.Sort(found)
	s.Empty(found, "a code has one type, so it has one status in all locations")
}

// codeUses reads the router source for each APIError literal with a Type and a Code, and each
// call to PaymentRequired. It skips a code that is not a constant, such as a parameter.
func (s *APIErrSuite) codeUses() []codeUse {
	root := filepath.Join("..", "..")
	apierrDir := filepath.Join(root, "api", "apierr")
	files := token.NewFileSet()
	parsed := map[string]*ast.File{}
	constants := map[string]map[string]ast.Expr{}
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return err
		}
		file, err := parser.ParseFile(files, name, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		parsed[name] = file
		dir := filepath.Dir(name)
		if constants[dir] == nil {
			constants[dir] = map[string]ast.Expr{}
		}
		for _, decl := range file.Decls {
			if gen, ok := decl.(*ast.GenDecl); ok && gen.Tok == token.CONST {
				for _, spec := range gen.Specs {
					value := spec.(*ast.ValueSpec)
					for i, ident := range value.Names {
						if i < len(value.Values) {
							constants[dir][ident.Name] = value.Values[i]
						}
					}
				}
			}
		}
		return nil
	})
	s.Require().NoError(err)

	// resolve returns the string that a code expression has, following constants and aliases.
	var resolve func(dir string, expr ast.Expr) (string, bool)
	resolve = func(dir string, expr ast.Expr) (string, bool) {
		switch expr := expr.(type) {
		case *ast.BasicLit:
			if expr.Kind != token.STRING {
				return "", false
			}
			code, err := strconv.Unquote(expr.Value)
			return code, err == nil
		case *ast.Ident:
			if value, ok := constants[dir][expr.Name]; ok {
				return resolve(dir, value)
			}
		case *ast.SelectorExpr:
			if pkg, ok := expr.X.(*ast.Ident); ok && pkg.Name == "apierr" {
				return resolve(apierrDir, expr.Sel)
			}
		}
		return "", false
	}
	isAPIErr := func(expr ast.Expr, name string) bool {
		switch expr := expr.(type) {
		case *ast.Ident:
			return expr.Name == name
		case *ast.SelectorExpr:
			pkg, ok := expr.X.(*ast.Ident)
			return ok && pkg.Name == "apierr" && expr.Sel.Name == name
		}
		return false
	}
	errorType := func(expr ast.Expr) (string, bool) {
		var name string
		switch expr := expr.(type) {
		case *ast.Ident:
			name = expr.Name
		case *ast.SelectorExpr:
			name = expr.Sel.Name
		}
		return strings.CutPrefix(name, "ErrorType")
	}

	var uses []codeUse
	for name, file := range parsed {
		dir := filepath.Dir(name)
		at := func(pos token.Pos) string {
			position := files.Position(pos)
			relative, err := filepath.Rel(root, position.Filename)
			s.Require().NoError(err)
			return fmt.Sprintf("%s:%d", relative, position.Line)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch node := node.(type) {
			case *ast.CompositeLit:
				if !isAPIErr(node.Type, "APIError") {
					return true
				}
				var typeExpr, codeExpr ast.Expr
				for _, element := range node.Elts {
					if field, ok := element.(*ast.KeyValueExpr); ok {
						if key, ok := field.Key.(*ast.Ident); ok {
							switch key.Name {
							case "Type":
								typeExpr = field.Value
							case "Code":
								codeExpr = field.Value
							}
						}
					}
				}
				if typeExpr == nil || codeExpr == nil {
					return true
				}
				kind, typeOK := errorType(typeExpr)
				code, codeOK := resolve(dir, codeExpr)
				if typeOK && codeOK {
					uses = append(uses, codeUse{position: at(node.Pos()), errorType: kind, code: code})
				}
			case *ast.CallExpr:
				if !isAPIErr(node.Fun, "PaymentRequired") || len(node.Args) == 0 {
					return true
				}
				if code, ok := resolve(dir, node.Args[0]); ok {
					uses = append(uses, codeUse{position: at(node.Pos()), errorType: "PaymentRequired", code: code})
				}
			}
			return true
		})
	}
	s.Require().True(slices.ContainsFunc(uses, func(use codeUse) bool {
		return use.code == "missing_customer" && use.errorType == "Authentication"
	}), "the guard did not find ErrMissingCustomer, so it reads no source")
	return uses
}
