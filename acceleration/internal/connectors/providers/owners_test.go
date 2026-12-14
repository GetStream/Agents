package providers_test

import (
	"io/fs"
	"path"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/connectors/providers"
)

// OwnersSuite reads who may own a connection of each built-in.
type OwnersSuite struct {
	suite.Suite
}

func TestOwnersSuite(t *testing.T) {
	suite.Run(t, new(OwnersSuite))
}

// A slack token is one person's, and a channel delivers messages only to an app connection, so
// these five take one owner each and every other built-in takes both. Defects caught: an owners
// line lost from one of the five, or added to a built-in that should take both.
func (s *OwnersSuite) TestEachBuiltInTakesTheOwnersItsConnectionsWorkWith() {
	only := map[string][]string{
		"slack":     {"user"},
		"slack_bot": {"app"},
		"telnyx":    {"app"},
		"whatsapp":  {"app"},
		"linq":      {"app"},
	}
	files, err := fs.Glob(providers.FS, "*.yaml")
	s.Require().NoError(err)
	s.Require().Greater(len(files), len(only))
	read := 0
	for _, file := range files {
		id := strings.TrimSuffix(path.Base(file), ".yaml")
		want, listed := only[id]
		if !listed {
			want = []string{"app", "user"}
		} else {
			read++
		}

		s.Equal(want, builtInManifest(s.T(), id).AllowedOwners(), id)
	}
	s.Equal(len(only), read, "every connector named above is a built-in")
}
