package errcode

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/suite"
)

type ErrcodeSuite struct {
	suite.Suite
	// declared contains the value of each string constant of errcode.go.
	declared map[string]bool
}

func TestErrcodeSuite(t *testing.T) {
	suite.Run(t, new(ErrcodeSuite))
}

func (s *ErrcodeSuite) SetupSuite() {
	file, err := parser.ParseFile(token.NewFileSet(), "errcode.go", nil, 0)
	s.Require().NoError(err)
	s.declared = map[string]bool{}
	ast.Inspect(file, func(node ast.Node) bool {
		literal, ok := node.(*ast.BasicLit)
		if ok && literal.Kind == token.STRING {
			value, err := strconv.Unquote(literal.Value)
			s.Require().NoError(err)
			s.declared[value] = true
		}
		return true
	})
}

// A code that has no entry and no reason to be excluded is not on the error codes page.
func (s *ErrcodeSuite) TestEveryCodeHasAnEntryOrIsExcluded() {
	known := map[string]bool{}
	for _, entry := range Entries {
		known[entry.Code] = true
		s.True(s.declared[entry.Code], "%s has an entry but is not a constant of errcode.go", entry.Code)
	}
	for code := range Excluded {
		known[code] = true
		s.True(s.declared[code], "%s is excluded but is not a constant of errcode.go", code)
	}
	for code := range s.declared {
		s.True(known[code], "%s has no entry in Entries and no reason in Excluded", code)
	}
}

func (s *ErrcodeSuite) TestNoCodeIsBothListedAndExcluded() {
	for _, entry := range Entries {
		_, excluded := Excluded[entry.Code]
		s.False(excluded, "%s has an entry and is excluded", entry.Code)
	}
}

// With two entries for one code, the page has two sections with the same anchor.
func (s *ErrcodeSuite) TestEachCodeHasOneEntry() {
	seen := map[string]bool{}
	for _, entry := range Entries {
		s.False(seen[entry.Code], "%s has more than one entry", entry.Code)
		seen[entry.Code] = true
	}
}

// The docs pages accept only ASCII text.
func (s *ErrcodeSuite) TestADescriptionHasOnlyASCII() {
	for _, entry := range Entries {
		s.NotEmpty(entry.Description, entry.Code)
		for _, r := range entry.Description {
			s.Less(r, rune(utf8.RuneSelf), "%s has the character %q", entry.Code, r)
		}
	}
}

func (s *ErrcodeSuite) TestTheDocURLOfACodeIsItsSectionOfThePage() {
	s.Equal("https://getstream.io/agents/docs/api/errors/#no_limit", DocURL("no_limit"))
}
