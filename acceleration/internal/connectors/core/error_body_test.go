package core

import (
	"net/url"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/suite"
)

type ErrorBodySuite struct {
	suite.Suite
}

func TestErrorBodySuite(t *testing.T) {
	suite.Run(t, new(ErrorBodySuite))
}

func (s *ErrorBodySuite) TestPathEscapeOnlyLeavesAmpersandAmongJSONEscapedBytes() {
	for b := range 256 {
		escaped := url.PathEscape(string([]byte{byte(b)}))
		for i := 0; i < len(escaped); i++ {
			c := escaped[i]
			s.GreaterOrEqual(c, byte(0x20), "byte 0x%02x produced control char", b)
			s.Less(c, byte(0x7f), "byte 0x%02x produced non-ASCII char", b)
			s.NotContains(`"\/<>`, string(c), "byte 0x%02x produced JSON-escaped char %q", b, c)
		}
		for _, form := range jsonEscaped(escaped) {
			if b == '&' {
				s.Contains([]string{escaped, `\u0026`}, form)
			} else {
				s.Equal(escaped, form, "byte 0x%02x differed under jsonEscaped", b)
			}
		}
	}
}

func (s *ErrorBodySuite) TestRedactionFromLargeInputsAvoidsAmplification() {
	slash100K := strings.Repeat("/", 100_000)
	bytes, allocs := measureAlloc(func() {
		forms := redactionFrom([]string{slash100K})
		s.NotEmpty(forms)
	})
	// Before the fix, 100 KB of '/' allocated ~43.7 MB and ~158 allocs.
	s.Less(bytes, uint64(15<<20))
	s.Less(allocs, uint64(60))

	slash10K := strings.Repeat("/", 10_000)
	singleAllocs := testing.AllocsPerRun(5, func() {
		_ = redactionFrom([]string{slash10K})
	})
	dupAllocs := testing.AllocsPerRun(5, func() {
		_ = redactionFrom([]string{slash10K, slash10K})
	})
	s.LessOrEqual(dupAllocs, singleAllocs+4)
	singleBytes, _ := measureAlloc(func() {
		_ = redactionFrom([]string{slash10K})
	})
	dupBytes, _ := measureAlloc(func() {
		_ = redactionFrom([]string{slash10K, slash10K})
	})
	s.LessOrEqual(dupBytes, singleBytes+64<<10)

	plain10K := strings.Repeat("a", 10_000)
	plainBytes, plainAllocs := measureAlloc(func() {
		_ = redactionFrom([]string{plain10K})
	})
	s.Less(plainBytes, uint64(100_000))
	s.Less(plainAllocs, uint64(25))

	space10K := strings.Repeat(" ", 10_000)
	spaceBytes, spaceAllocs := measureAlloc(func() {
		_ = redactionFrom([]string{space10K})
	})
	s.Less(spaceBytes, uint64(1<<20))
	s.Less(spaceAllocs, uint64(50))
}

func (s *ErrorBodySuite) TestRedactionFromMaxSkipsOversizedForms() {
	const slashSecret = "a/b"
	s.Empty(redactionFromMax([]string{slashSecret}, 2))

	forms4 := redactionFromMax([]string{slashSecret}, 4)
	s.Len(forms4, 2) // "a\/b" and "a/b"

	forms6 := redactionFromMax([]string{slashSecret}, 6)
	s.Len(forms6, 3) // "a%2fb", "a\/b", "a/b"

	forms8 := redactionFromMax([]string{"a&b"}, 7)
	s.Len(forms8, 3) // "a%2526b", "a%26b", "a&b" (skips "a\u0026b" len 8)
}

func measureAlloc(fn func()) (uint64, uint64) {
	// Warm up any one-time runtime/package state before reading MemStats.
	fn()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc, after.Mallocs - before.Mallocs
}
