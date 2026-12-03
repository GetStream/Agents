// Package quote cuts text the router repeats in an error message or a log line.
package quote

import "unicode/utf8"

// Limit is the most bytes of a value the caller sent that an error message may repeat
// (.claude/skills/go/errors.md). Without it a guest could send a very long value, such as a
// tool name, and make the router build and send an error as large as the request.
const Limit = 200

// Value is a caller's value cut to Limit bytes, for an error message to repeat.
func Value(text string) string { return CutAtRune(text, Limit) }

// CutAtRune is text cut to at most limit bytes without splitting a UTF-8 character: when the
// cut falls inside one, it moves back to the start of that character. Text that is not UTF-8
// moves back at most utf8.UTFMax-1 bytes. A tool's result is cut by core.CutResult instead,
// which adds a marker for the model.
func CutAtRune(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	end := limit
	for end > 0 && end > limit-(utf8.UTFMax-1) && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}
