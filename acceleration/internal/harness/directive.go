package harness

import (
	"encoding/json"
	"strconv"
	"strings"
)

// Directive kinds. A model that wants help writes one of these into its reply, and the
// scanner takes it back out before the reply reaches the voice.
const (
	kindAsk  = "ask"
	kindDrop = "drop"
	// kindCall is a tool call written as a tag, `<call tool="book_room" nights=3
	// arrival="18:45"/>`, which a model can write after the tags it has seen. Spoken, it
	// runs nothing while the reply says it did.
	kindCall = "call"
)

// tagLimit bounds how much text may be held back waiting for an opening tag to finish.
// A model that writes a lone angle bracket and then talks for a paragraph must not
// silence the agent while the scanner waits for a "greater than" that is never coming.
const tagLimit = 256

// directive is a request the model made of the harness rather than of the caller.
type directive struct {
	source string
	frames string
	// kind is ask, drop or call.
	kind string
	// skill names which skill the request is for, or for a call, which tool.
	skill string
	// arguments are a call's attributes other than its tool.
	arguments map[string]any
	// body is what was asked for. A drop has none.
	body string
}

// scanner splits a streaming reply into the part that is spoken and the directives that
// are not.
//
// It exists because a model emits a few characters at a time: a tag arrives in pieces,
// so the text before one cannot be spoken until enough of the next piece has arrived to
// know whether a tag is starting. Everything that cannot yet be a tag is released
// immediately, because the caller is listening to the gap.
type scanner struct {
	// pending is text held back because it might be the start of a tag, or the body of
	// one that has not closed.
	pending strings.Builder
	// open is the directive being read, when the scanner is inside one.
	open *directive
}

// Add takes a delta of the reply and returns the part of it that may be spoken, along
// with every directive that finished within it.
func (s *scanner) Add(text string) (string, []directive) {
	s.pending.WriteString(text)

	var speech strings.Builder
	var directives []directive

	for {
		buffered := s.pending.String()
		if buffered == "" {
			break
		}

		if s.open != nil {
			body, rest, closed := splitClosing(buffered, s.open.kind)
			if !closed {
				break
			}
			s.open.body = strings.TrimSpace(body)
			directives = append(directives, *s.open)
			s.open = nil
			s.reset(rest)
			continue
		}

		before, rest, found := strings.Cut(buffered, "<")
		speech.WriteString(before)
		if !found {
			s.reset("")
			break
		}

		tag := "<" + rest
		opened, remainder, state := openTag(tag)

		// Nothing can be decided until the rest of the tag arrives. Waiting for one that
		// never comes would silence the agent, so a bracket that has gone on too long to
		// be a tag stops being treated as one.
		if state == tagIncomplete && len(tag) <= tagLimit {
			s.reset(tag)
			return speech.String(), directives
		}

		switch state {
		case tagIncomplete, tagAbsent:
			// A bracket that cannot start a tag is just something the model said.
			speech.WriteString("<")
			s.reset(rest)
		case tagSelfClosed:
			directives = append(directives, opened)
			s.reset(remainder)
		case tagOpened:
			s.open = &opened
			s.reset(remainder)
		}
	}

	return speech.String(), directives
}

// Flush releases what is left at the end of a reply.
//
// Text held back for a tag that never arrived was only ever text, so it is spoken. A
// directive that never closed is dropped: half a request is not a request, and its body
// was never meant to be heard.
func (s *scanner) Flush() string {
	defer s.Reset()
	if s.open != nil {
		return ""
	}
	return s.pending.String()
}

// Reset forgets a reply that has ended, whether it finished or was interrupted.
func (s *scanner) Reset() {
	s.pending.Reset()
	s.open = nil
}

func (s *scanner) reset(text string) {
	s.pending.Reset()
	s.pending.WriteString(text)
}

// tagState is what could be made of the text starting at an angle bracket.
type tagState int

const (
	// tagIncomplete means it may yet become a tag, once more text arrives.
	tagIncomplete tagState = iota
	// tagAbsent means it cannot become one.
	tagAbsent
	// tagOpened means a tag was read and its body follows.
	tagOpened
	// tagSelfClosed means a tag was read that has no body.
	tagSelfClosed
)

// openTag reads an opening tag from text that begins with an angle bracket, returning the
// directive, the text after the tag, and what could be made of it.
func openTag(text string) (directive, string, tagState) {
	kind, ok := openingKind(text)
	if !ok {
		if couldOpen(text) {
			return directive{}, "", tagIncomplete
		}
		return directive{}, "", tagAbsent
	}

	head, rest, closed := splitTagEnd(text)
	if !closed {
		return directive{}, "", tagIncomplete
	}

	attrs := parseAttributes(head, kind)
	found := directive{
		kind:   kind,
		skill:  quotedAttr(attrs, "skill"),
		source: quotedAttr(attrs, "source"),
		frames: quotedAttr(attrs, "frames"),
	}
	if kind == kindCall {
		// A call names its tool. Without one, "<call>" is something the model said, and
		// read as a tag it would hold back the rest of the reply for a close never coming.
		found.skill = quotedAttr(attrs, "tool")
		if found.skill == "" {
			return directive{}, "", tagAbsent
		}
		found.arguments = callArguments(attrs)
	}
	if strings.HasSuffix(head, "/") {
		return found, rest, tagSelfClosed
	}
	return found, rest, tagOpened
}

// openingKind reports which directive an opening tag starts, if any. The name must be
// followed by something that could not be part of a longer word, so a model saying
// "<asking>" is not read as a request for help.
func openingKind(text string) (string, bool) {
	for _, kind := range []string{kindAsk, kindDrop, kindCall} {
		prefix := "<" + kind
		if !strings.HasPrefix(text, prefix) {
			continue
		}
		if rest := text[len(prefix):]; rest == "" || isTagSpace(rest[0]) || rest[0] == '>' || rest[0] == '/' {
			return kind, true
		}
	}
	return "", false
}

// couldOpen reports whether more text might still turn this into an opening tag.
func couldOpen(text string) bool {
	for _, kind := range []string{kindAsk, kindDrop, kindCall} {
		if strings.HasPrefix("<"+kind, text) {
			return true
		}
	}
	return false
}

// splitClosing separates a directive's body from what follows its closing tag.
func splitClosing(text, kind string) (string, string, bool) {
	body, rest, found := strings.Cut(text, "</"+kind+">")
	return body, rest, found
}

// isTagSpace reports whether b is ASCII whitespace permitted inside an opening directive tag.
func isTagSpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

// splitTagEnd splits text at the first '>' outside double-quoted attribute values so
// expressions such as query="price > 100" do not prematurely close an opening tag. Only a '"'
// immediately following '=' opens a quoted value, matching parseAttributes so bare values
// containing '"' (such as size=5") do not desynchronise quoting.
func splitTagEnd(text string) (head, rest string, closed bool) {
	inQuote := false
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			if inQuote && i+1 < len(text) {
				i++
			}
		case '"':
			if inQuote {
				inQuote = false
			} else if i > 0 && text[i-1] == '=' {
				inQuote = true
			}
		case '>':
			if !inQuote {
				return text[:i], text[i+1:], true
			}
		}
	}
	return "", "", false
}

// cutQuoted reads the body of a double-quoted value starting after its opening '"', handling
// escaped quotes and backslashes, and returns the decoded value and remaining tail.
func cutQuoted(text string) (value, tail string, closed bool) {
	var out strings.Builder
	for i := 0; i < len(text); i++ {
		switch text[i] {
		case '\\':
			if i+1 < len(text) && (text[i+1] == '"' || text[i+1] == '\\') {
				out.WriteByte(text[i+1])
				i++
				continue
			}
			out.WriteByte(text[i])
		case '"':
			return out.String(), text[i+1:], true
		default:
			out.WriteByte(text[i])
		}
	}
	return "", "", false
}

type tagAttr struct {
	key    string
	value  string
	quoted bool
}

// parseAttributes reads key=value pairs from an opening tag head left to right, skipping
// quoted strings intact and skipping valueless tokens so neither values containing '>' or
// 'key="val"' nor stray flags interfere with subsequent attributes.
func parseAttributes(head, kind string) []tagAttr {
	var attrs []tagAttr
	rest := strings.TrimSuffix(strings.TrimPrefix(head, "<"+kind), "/")
	for {
		rest = strings.TrimLeft(rest, " \t\r\n")
		if rest == "" {
			break
		}
		eq := strings.IndexByte(rest, '=')
		if eq < 0 {
			break
		}
		space := strings.IndexAny(rest, " \t\r\n")
		if space >= 0 && space < eq {
			rest = rest[space+1:]
			continue
		}
		key, value := rest[:eq], rest[eq+1:]
		if key == "" || strings.ContainsRune(key, '"') {
			if space < 0 {
				break
			}
			rest = rest[space+1:]
			continue
		}
		if strings.HasPrefix(value, `"`) {
			quoted, tail, closed := cutQuoted(value[1:])
			if !closed {
				break
			}
			attrs = append(attrs, tagAttr{key: key, value: quoted, quoted: true})
			rest = tail
			continue
		}
		end := strings.IndexAny(value, " \t\r\n")
		if end < 0 {
			end = len(value)
		}
		attrs = append(attrs, tagAttr{key: key, value: value[:end]})
		rest = value[end:]
	}
	return attrs
}

// quotedAttr returns the first quoted attribute named name, or empty if absent or unquoted.
func quotedAttr(attrs []tagAttr, name string) string {
	for _, a := range attrs {
		if a.key == name && a.quoted {
			return a.value
		}
	}
	return ""
}

// callArguments turns parsed tag attributes other than tool into call arguments. A quoted
// value is a string. A bare one is a number or a boolean when it reads as one, as in
// nights=3, and a string otherwise.
func callArguments(attrs []tagAttr) map[string]any {
	arguments := make(map[string]any, len(attrs))
	for _, a := range attrs {
		if a.key == "tool" {
			continue
		}
		if a.quoted {
			arguments[a.key] = a.value
		} else {
			arguments[a.key] = bareValue(a.value)
		}
	}
	return arguments
}

func bareValue(value string) any {
	if parsed, err := strconv.ParseBool(value); err == nil {
		return parsed
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return json.Number(value)
	}
	return value
}
