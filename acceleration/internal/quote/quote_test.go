package quote

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValueIsCutAtTheLimitWithoutSplittingACharacter(t *testing.T) {
	for label, test := range map[string]struct{ text, shown string }{
		"short":              {"transfer", "transfer"},
		"at the limit":       {strings.Repeat("n", Limit), strings.Repeat("n", Limit)},
		"one past the limit": {strings.Repeat("n", Limit+1), strings.Repeat("n", Limit)},
		// The cut falls inside the second byte of the last character, so it moves back to its start.
		"a character over the limit": {strings.Repeat("n", Limit-1) + "é" + "tail", strings.Repeat("n", Limit-1)},
	} {
		require.Equal(t, test.shown, Value(test.text), label)
	}
}
