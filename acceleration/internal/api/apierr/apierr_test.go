package apierr

import (
	"errors"
	"go/ast"
	"go/constant"
	"go/parser"
	"go/token"
	"go/types"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type APIErrSuite struct {
	suite.Suite
}

func TestAPIErrSuite(t *testing.T) {
	suite.Run(t, new(APIErrSuite))
}

func (s *APIErrSuite) TestEveryErrorTypeIsAnsweredWithItsOwnStatus() {
	statuses := map[int]ErrorType{}
	for _, known := range errorTypes {
		failure := APIError{Type: known.errorType, Message: "x"}
		s.Require().Equal(known.status, failure.Status(), known.errorType)
		s.Require().NotContains(statuses, failure.Status(), "two types answer %d", failure.Status())
		statuses[failure.Status()] = known.errorType
	}
	s.Require().Equal(http.StatusInternalServerError, APIError{Type: "made_up"}.Status())
}

// A type left out of errorTypes would reach a client as a 500 with an empty code.
func (s *APIErrSuite) TestEveryDeclaredErrorTypeIsRegistered() {
	registered := map[ErrorType]bool{}
	for _, known := range errorTypes {
		s.NotEmpty(known.code, known.errorType)
		s.GreaterOrEqual(known.status, 400, known.errorType)
		s.LessOrEqual(known.status, 599, known.errorType)
		registered[known.errorType] = true
	}

	for name, declared := range s.declaredErrorTypes() {
		s.True(registered[declared], "%s is not in errorTypes", name)
	}
}

// declaredErrorTypes reads the ErrorType constants from the package's source, since Go keeps no list of them at run time.
func (s *APIErrSuite) declaredErrorTypes() map[string]ErrorType {
	names, err := filepath.Glob("*.go")
	s.Require().NoError(err)

	fset := token.NewFileSet()
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		s.Require().NoError(err)
		files = append(files, file)
	}

	// Without an importer the imports do not resolve, which the constants do not need: Check's errors are dropped.
	config := types.Config{Error: func(error) {}}
	pkg, _ := config.Check("apierr", fset, files, nil)

	declared := map[string]ErrorType{}
	for _, name := range pkg.Scope().Names() {
		known, ok := pkg.Scope().Lookup(name).(*types.Const)
		if !ok {
			continue
		}
		if !types.Identical(known.Type(), pkg.Scope().Lookup("ErrorType").Type()) && !strings.HasPrefix(name, "ErrorType") {
			continue
		}
		declared[name] = ErrorType(constant.StringVal(known.Val()))
	}
	s.Require().Contains(declared, "ErrorTypeTimeout")
	return declared
}

// A type that is answered with another type's code would send a client down the wrong branch.
func (s *APIErrSuite) TestATypeHasItsOwnCode() {
	s.Equal("unauthenticated", New(ErrorTypeAuthentication, "x").Code)
	s.Equal("timeout", New(ErrorTypeTimeout, "x").Code)
	s.Empty(New("made_up", "x").Code)
}

// A status that gets another status's type would be answered with that other status.
func (s *APIErrSuite) TestAStatusHasTheTypeAnsweredWithIt() {
	s.Equal(ErrorTypeNotAcceptable, StatusError(http.StatusNotAcceptable, "x").Type)
	s.Equal(ErrorTypeInvalidRequest, StatusError(http.StatusTeapot, "x").Type, "no type is answered with a 418")
}

type failureWithHeaders struct {
	APIError
	headers http.Header
}

// A match on the APIError type alone would miss a type that embeds it.
func (s *APIErrSuite) TestOfReturnsTheFailureATypeEmbeds() {
	failure := APIError{Type: ErrorTypeRateLimited, Code: "user_limit_reached", Message: "spent"}

	plain, ok := Of(failure)
	s.True(ok)
	s.Equal(failure, plain)

	embedded, ok := Of(failureWithHeaders{APIError: failure, headers: http.Header{"Retry-After": {"5"}}})
	s.True(ok)
	s.Equal(failure, embedded)
}

// A match on any error would send a caller the text of a failure that is not its own.
func (s *APIErrSuite) TestOfReturnsFalseForAnythingElse() {
	for _, other := range []any{nil, errors.New("dial tcp 10.0.0.7"), struct{ Code string }{"x"}} {
		failure, ok := Of(other)
		s.False(ok, "%v", other)
		s.Empty(failure)
	}
}
