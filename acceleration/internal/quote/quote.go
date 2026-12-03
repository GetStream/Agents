// Package quote cuts text the router repeats in a message or a log line.
package quote

import "unicode/utf8"

// Limit is the longest value a caller sent that an error repeats. A body that is not JSON at
// all is refused as one string and an upload's is megabytes of a customer's document, and a
// tool's name has no length limit: without a cut, a guest
// could make one request build and send an error of any size (.claude/skills/go/errors.md).
const Limit = 200

// Value is a value the caller sent as an error may repeat it: cut at Limit.
func Value(text string) string { return CutAtRune(text, Limit) }

// CutAtRune is text cut to at most limit bytes, never splitting a UTF-8 sequence: the cut
// moves back to the start of the rune it falls in, at most utf8.UTFMax-1 bytes, so text that
// is not UTF-8 is still cut near limit. core.CutResult does the same for a result, at
// MaxResultBytes and with a marker the model reads, so it does not fit a log line.
func CutAtRune(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	end := limit
	for end > limit-(utf8.UTFMax-1) && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end]
}
