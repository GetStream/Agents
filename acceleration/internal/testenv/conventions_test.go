package testenv

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

type parsedGoFile struct {
	rel  string
	file *ast.File
}

var (
	parsedOnce  sync.Once
	parsedFset  *token.FileSet
	parsedFiles []parsedGoFile
	parsedErr   error
)

func loadAccelerationGo(t *testing.T) (*token.FileSet, []parsedGoFile) {
	t.Helper()
	parsedOnce.Do(func() {
		root := filepath.Join("..", "..")
		parsedFset = token.NewFileSet()
		parsedErr = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				switch entry.Name() {
				case "vendor", "testdata", ".git":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			parsed, err := parser.ParseFile(parsedFset, path, nil, parser.SkipObjectResolution)
			if err != nil {
				return err
			}
			parsedFiles = append(parsedFiles, parsedGoFile{
				rel:  filepath.ToSlash(rel),
				file: parsed,
			})
			return nil
		})
	})
	require.NoError(t, parsedErr)
	return parsedFset, parsedFiles
}

func isTestOrTestHelper(rel string) bool {
	if rel == "internal/testenv/conventions_test.go" {
		return false
	}
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	// Shared test helper packages such as internal/store/storetest, internal/usage/usagetest, internal/testenv.
	parts := strings.Split(filepath.Dir(rel), "/")
	last := parts[len(parts)-1]
	return last == "testenv" || strings.HasSuffix(last, "test")
}

func checkGlobalRedisFlushOrWildcardKeys(fset *token.FileSet, file *ast.File) []string {
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.SelectorExpr:
			switch node.Sel.Name {
			case "Flushdb", "Flushall", "FlushDB", "FlushAll":
				violations = append(violations, fset.Position(node.Pos()).String()+": calls "+node.Sel.Name)
			}
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(node.Value)
			if err != nil {
				return true
			}
			upper := strings.ToUpper(val)
			if strings.Contains(upper, "FLUSHDB") || strings.Contains(upper, "FLUSHALL") {
				violations = append(violations, fset.Position(node.Pos()).String()+": string contains FLUSHDB/FLUSHALL")
			}
			if strings.Contains(upper, "KEYS '*'") || strings.Contains(upper, `KEYS "*"`) || strings.TrimSpace(upper) == "KEYS *" {
				violations = append(violations, fset.Position(node.Pos()).String()+": string contains bare KEYS *")
			}
		}
		return true
	})
	return violations
}

func checkNonZeroRedisDB(fset *token.FileSet, file *ast.File) []string {
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		typeName := selectorTypeName(lit.Type)
		var fieldName string
		switch typeName {
		case "rueidis.ClientOption":
			fieldName = "SelectDB"
		case "asynq.RedisClientOpt":
			fieldName = "DB"
		default:
			return true
		}
		for _, elt := range lit.Elts {
			kv, ok := elt.(*ast.KeyValueExpr)
			if !ok {
				continue
			}
			key, ok := kv.Key.(*ast.Ident)
			if !ok || key.Name != fieldName {
				continue
			}
			if isZeroOrAllowedRedisDB(kv.Value) {
				continue
			}
			violations = append(violations, fset.Position(kv.Pos()).String()+": "+typeName+"."+fieldName+" must be 0 (isolate with key prefixes on DB 0)")
		}
		return true
	})
	return violations
}

func selectorTypeName(expr ast.Expr) string {
	sel, ok := expr.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return pkg.Name + "." + sel.Sel.Name
}

func isZeroOrAllowedRedisDB(expr ast.Expr) bool {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.INT {
		n, err := strconv.Atoi(lit.Value)
		return err == nil && n == 0
	}
	// usagetest.RedisDB is pinned to 0 in internal/usage/usagetest.
	if selectorTypeName(expr) == "usagetest.RedisDB" {
		return true
	}
	return false
}

func checkIdlePoolSmallerThanOpenPool(fset *token.FileSet, file *ast.File) []string {
	var violations []string
	ast.Inspect(file, func(n ast.Node) bool {
		var body *ast.BlockStmt
		switch fn := n.(type) {
		case *ast.FuncDecl:
			body = fn.Body
		case *ast.FuncLit:
			body = fn.Body
		default:
			return true
		}
		if body == nil {
			return true
		}
		maxOpen, hasOpen := -1, false
		maxIdle, hasIdle := -1, false
		var idlePos token.Pos
		for _, stmt := range body.List {
			exprStmt, ok := stmt.(*ast.ExprStmt)
			if !ok {
				continue
			}
			call, ok := exprStmt.X.(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				continue
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				continue
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.INT {
				continue
			}
			val, err := strconv.Atoi(lit.Value)
			if err != nil {
				continue
			}
			switch sel.Sel.Name {
			case "SetMaxOpenConns":
				maxOpen, hasOpen = val, true
			case "SetMaxIdleConns":
				maxIdle, hasIdle = val, true
				idlePos = call.Pos()
			}
		}
		if hasOpen && hasIdle && maxOpen > 0 && maxIdle < maxOpen {
			violations = append(violations,
				fset.Position(idlePos).String()+": SetMaxIdleConns("+strconv.Itoa(maxIdle)+") < SetMaxOpenConns("+strconv.Itoa(maxOpen)+")")
		}
		return true
	})
	return violations
}

func checkProcessGlobalMutationsInParallelFile(fset *token.FileSet, file *ast.File) []string {
	var hasParallel bool
	var globals []string
	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			switch fun.Sel.Name {
			case "Parallel", "RunParallelSuite", "RunParallel":
				hasParallel = true
			case "SetDefault":
				if pkg, ok := fun.X.(*ast.Ident); ok && pkg.Name == "slog" {
					globals = append(globals, fset.Position(call.Pos()).String()+": slog.SetDefault")
				}
			case "NumGoroutine":
				if pkg, ok := fun.X.(*ast.Ident); ok && pkg.Name == "runtime" {
					globals = append(globals, fset.Position(call.Pos()).String()+": runtime.NumGoroutine")
				}
			}
		case *ast.Ident:
			if fun.Name == "runSuite" {
				hasParallel = true
			}
		}
		return true
	})
	if hasParallel {
		return globals
	}
	return nil
}

// TestNoGlobalRedisFlushOrWildcardKeysInTests forbids FLUSHDB, FLUSHALL, and bare "KEYS *"
// in tests and test helper packages. Parallel test packages share Redis database 0 and must
// isolate state by key prefix (store.Redis.KeyPrefix + prefix-scoped UNLINK), never by wiping
// a whole Redis database.
func TestNoGlobalRedisFlushOrWildcardKeysInTests(t *testing.T) {
	t.Parallel()
	fset, files := loadAccelerationGo(t)
	var violations []string
	for _, f := range files {
		if !isTestOrTestHelper(f.rel) {
			continue
		}
		violations = append(violations, checkGlobalRedisFlushOrWildcardKeys(fset, f.file)...)
	}
	slices.Sort(violations)
	require.Empty(t, violations, "tests share Redis DB 0 across parallel packages: use key prefixes and prefix-scoped UNLINK instead of FLUSHDB/FLUSHALL/KEYS *")
}

// TestNoNonZeroRedisDBInTests forbids selecting a non-zero Redis database in test code.
// Separate test binaries (go test -p N) cannot coordinate numeric DB slots without colliding;
// every test uses Redis DB 0 with a unique key prefix or unique Asynq queue name.
func TestNoNonZeroRedisDBInTests(t *testing.T) {
	t.Parallel()
	fset, files := loadAccelerationGo(t)
	var violations []string
	for _, f := range files {
		if !isTestOrTestHelper(f.rel) {
			continue
		}
		violations = append(violations, checkNonZeroRedisDB(fset, f.file)...)
	}
	slices.Sort(violations)
	require.Empty(t, violations, "tests must stay on Redis DB 0 and isolate keys by prefix so parallel packages never collide")
}

// TestNoIdlePoolSmallerThanOpenPool ensures no function sets SetMaxIdleConns(M) smaller than
// SetMaxOpenConns(N) using constant literals. Keeping idle < open causes database/sql to open
// and close TCP connections on every parallel burst, producing TIME_WAIT/EOF waves under CI.
func TestNoIdlePoolSmallerThanOpenPool(t *testing.T) {
	t.Parallel()
	fset, files := loadAccelerationGo(t)
	var violations []string
	for _, f := range files {
		if f.rel == "internal/testenv/conventions_test.go" {
			continue
		}
		violations = append(violations, checkIdlePoolSmallerThanOpenPool(fset, f.file)...)
	}
	slices.Sort(violations)
	require.Empty(t, violations, "keep SetMaxIdleConns >= SetMaxOpenConns to avoid TCP connection churn under parallel tests")
}

// parallelGlobalAllowlist lists test files that temporarily mutate slog.SetDefault or inspect
// runtime.NumGoroutine while another test in the same file uses parallel execution. Do not add
// new entries: pass an explicit *slog.Logger to the component under test instead.
var parallelGlobalAllowlist = map[string]string{}

// TestNoProcessGlobalMutationsInParallelTests forbids mutating slog.SetDefault or reading
// runtime.NumGoroutine in any test file that runs tests in parallel. Process-global state
// races and leaks across parallel tests in the same package.
func TestNoProcessGlobalMutationsInParallelTests(t *testing.T) {
	t.Parallel()
	fset, files := loadAccelerationGo(t)
	var violations []string
	for _, f := range files {
		if !strings.HasSuffix(f.rel, "_test.go") || f.rel == "internal/testenv/conventions_test.go" {
			continue
		}
		if _, allowed := parallelGlobalAllowlist[f.rel]; allowed {
			continue
		}
		violations = append(violations, checkProcessGlobalMutationsInParallelFile(fset, f.file)...)
	}
	slices.Sort(violations)
	require.Empty(t, violations, "parallel tests must not mutate slog.SetDefault or assert on runtime.NumGoroutine; inject a per-test *slog.Logger instead")
}

// TestConventionGuardsDetectViolations verifies every AST rule flags its forbidden pattern.
func TestConventionGuardsDetectViolations(t *testing.T) {
	t.Parallel()
	parse := func(src string) (*token.FileSet, *ast.File) {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "sample_test.go", src, parser.SkipObjectResolution)
		require.NoError(t, err)
		return fset, f
	}

	fset, f := parse(`package p; func f() { _ = c.B().Flushdb(); _ = "FLUSHALL"; _ = "KEYS '*'" }`)
	require.Len(t, checkGlobalRedisFlushOrWildcardKeys(fset, f), 3)

	fset, f = parse(`package p; func f() { _ = rueidis.ClientOption{SelectDB: 2}; _ = asynq.RedisClientOpt{DB: 1}; _ = rueidis.ClientOption{SelectDB: 0} }`)
	require.Len(t, checkNonZeroRedisDB(fset, f), 2)

	fset, f = parse(`package p; func f(db *sql.DB) { db.SetMaxOpenConns(10); db.SetMaxIdleConns(2) }`)
	require.Len(t, checkIdlePoolSmallerThanOpenPool(fset, f), 1)

	fset, f = parse(`package p; func TestA(t *testing.T) { t.Parallel(); slog.SetDefault(nil); _ = runtime.NumGoroutine() }`)
	require.Len(t, checkProcessGlobalMutationsInParallelFile(fset, f), 2)
}
