package core

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

// DescriptionBytes bounds a provider's error_description on a log line: 256 B, the owner's
// choice (AI-1245, agreed 2026-10-14), enough for the sentence RFC 6749 section 5.2 means it
// to be while a provider's page of text cannot fill the line.
const DescriptionBytes = 256

// LoggedDescription is a provider's error_description (RFC 6749 sections 4.1.2.1 and 5.2) as a
// log line has it: each of secrets replaced by [redacted], every literal or encoded scheme:// URL
// reduced to its scheme and host or "<url>" (KeepHosts), cut to DescriptionBytes at a UTF-8
// boundary. secrets are what
// the request carried that the provider may echo, such as the refresh token and the client
// secret; one of a byte or none is left alone, as redactionOf leaves it.
//
// Example: "refresh token rt-1 revoked, see https://idp.example/e?t=rt-1" with secret rt-1 is
// "refresh token [redacted] revoked, see https://idp.example".
func LoggedDescription(text string, secrets ...string) string {
	if text == "" {
		return ""
	}
	return quote.CutAtRune(KeepHosts(redactionFromMax(secrets, len(text)).apply(text, true)), DescriptionBytes)
}

// MessageBytes bounds provider_message on a log line (LoggedMessage): 1 KiB, the ticket's choice
// (AI-1242), enough for a provider's error sentence while a gateway's HTML page cannot fill the
// log.
const MessageBytes = 1 << 10

// LoggedMessage is what err, the error a failed call returned, says, for its log line: the
// tool's own words for an MCP isError (ToolError, whose Error is its Message), the SDK's
// or the JSON-RPC error's text, or the refusal's reason (session's dispatcher.recheck), and
// for an UnreachedError its Message followed by its Err's text. Empty for nil.
//
// Every literal or encoded scheme:// URL in it reduces to its scheme and host or "<url>", since
// its userinfo, path or query can carry a token. The text is searched rather than a *url.Error
// unwrapped: the MCP SDK also flattens one into text with %v, where errors.As no longer finds it
// (go-sdk v1.8.0 mcp/streamable.go:2174 and :2560), and a connector's endpoints are all https
// (internal/connectors/core/AGENTS.md, «Untrusted values cannot steer a request»). It is then
// passed through redact, when it is not nil: the call's Exchange.Redact, which takes out the
// last request's path and query and the strings of its credential, since the MCP client puts a
// JSON-RPC error's message, and a tool its isError text, in the error, and a provider may echo
// either there (AI-1244). It is then cut to MessageBytes at a UTF-8 boundary. The session's
// dispatcher logs it for a session's tool call, and a connection's validate for a credential the
// provider refused (api.checkConnection).
//
// Example: `Post "https://crm.example/mcp?access_token=x": EOF` is logged as
// `Post "https://crm.example": EOF`, and `invalid token <the token> for /primary/mcp` as
// `invalid token [redacted] for [redacted]`.
func LoggedMessage(err error, redact func(string) string) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	// What an UnreachedError hides from the model is what the line is for.
	if unreached, ok := errors.AsType[*UnreachedError](err); ok && unreached.Err != nil {
		text += ": " + unreached.Err.Error()
	}
	text = KeepHosts(text)
	if redact != nil {
		text = redact(text)
	}
	return quote.CutAtRune(text, MessageBytes)
}

// LoggedBody is the start of a 4xx's or a 5xx's body (Exchange.ErrorBody, already redacted) as
// a log line has it: without the UTF-8 sequence its 1 KiB cut may end inside, with every literal
// or encoded scheme:// URL reduced to its scheme and host or "<url>" (KeepHosts), at most
// maxErrorExcerpt bytes.
func LoggedBody(body string) string {
	return quote.CutAtRune(KeepHosts(wholeRunes(body)), maxErrorExcerpt)
}

// anyURL matches a scheme (including digit-leading ones) and a literal, JSON-escaped, or
// percent-encoded "://" separator. It stops at ASCII whitespace or an unescaped quote because
// error strings escape inner quotes as \" and backslashes as \\.
var anyURL = regexp.MustCompile(`(?i)(?:[a-z][a-z0-9+.-]*|[0-9][0-9+.-]*)(?::|%3a)(?:\\?/|%2f){2}(?:\\[^\s]|[^\s"\\])+`)

// redactedURL replaces any URL that fails decoding, parsing, or host validation.
const redactedURL = "<url>"

// KeepHosts reduces every scheme:// URL (literal, JSON-escaped, or percent-encoded) to its
// decoded scheme and host, because userinfo, paths, and queries can carry tokens. A URL that
// fails to parse or has an empty, unsafe, or non-hostname host becomes "<url>". Opaque URIs
// without a :// separator (literal or encoded, such as data:, javascript:, or mailto:) stay
// unchanged in free-form text; structured URL values use HostOnlyURLOr. Matching stops at
// ASCII whitespace or an unescaped quote, so a literal backslash before whitespace stays
// outside the URL.
//
// Example: `Post "https://crm.example/mcp?access_token=x": EOF` is
// `Post "https://crm.example": EOF`.
func KeepHosts(text string) string {
	return anyURL.ReplaceAllStringFunc(text, origin)
}

// origin returns raw's decoded scheme and host without userinfo, path, query, or fragment, or
// "<url>" when decoding, parsing, or host validation fails.
func origin(raw string) string {
	normalized := unescapeSlashes(raw)
	if hasPercentEncodedSeparator(normalized) {
		if _, err := url.PathUnescape(normalized); err != nil {
			return redactedURL
		}
		normalized = unescapeURLDelimiters(normalized)
	}
	parsed, err := url.Parse(normalized)
	if err != nil || hasUnsafeHost(parsed.Host) || hasInvalidHostname(parsed.Host, parsed.Hostname()) {
		return redactedURL
	}
	return parsed.Scheme + "://" + parsed.Host
}

// unescapeURLDelimiters decodes only the seven RFC 3986 section 2.2 general delimiters so url.Parse
// can split the URL while non-delimiter percent escapes in the host still fail validation.
func unescapeURLDelimiters(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '%' && i+2 < len(raw) {
			if delim, ok := unescapeURLDelimiter(raw[i+1], raw[i+2]); ok {
				b.WriteByte(delim)
				i += 2
				continue
			}
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

func unescapeURLDelimiter(hi, lo byte) (byte, bool) {
	if lo >= 'A' && lo <= 'F' {
		lo += 'a' - 'A'
	}
	switch {
	case hi == '3' && lo == 'a':
		return ':', true
	case hi == '2' && lo == 'f':
		return '/', true
	case hi == '3' && lo == 'f':
		return '?', true
	case hi == '2' && lo == '3':
		return '#', true
	case hi == '4' && lo == '0':
		return '@', true
	case hi == '5' && lo == 'b':
		return '[', true
	case hi == '5' && lo == 'd':
		return ']', true
	default:
		return 0, false
	}
}

// unescapeSlashes turns unescaped \/ pairs into / while leaving \\/ intact, so an escaped
// backslash before a slash never turns into a valid host.
func unescapeSlashes(raw string) string {
	if !strings.Contains(raw, `\/`) {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	for i := 0; i < len(raw); i++ {
		if raw[i] == '\\' && i+1 < len(raw) {
			if raw[i+1] == '/' {
				b.WriteByte('/')
			} else {
				b.WriteByte('\\')
				b.WriteByte(raw[i+1])
			}
			i++
			continue
		}
		b.WriteByte(raw[i])
	}
	return b.String()
}

// hasPercentEncodedSeparator reports whether raw's scheme separator uses %3A or %2F after
// unescapeSlashes turns unescaped \/ pairs into /.
func hasPercentEncodedSeparator(raw string) bool {
	i := strings.IndexAny(raw, ":%")
	return i >= 0 && !strings.HasPrefix(raw[i+1:], "//")
}

// hasInvalidHostname rejects empty hostnames and non-IPv6 hosts with delimiter or non-ASCII
// bytes that net/url.Parse accepts, such as RFC 3986 sub-delims, <, >, ], _, and ~.
func hasInvalidHostname(host, hostname string) bool {
	if hostname == "" {
		return true
	}
	if strings.HasPrefix(host, "[") {
		return false
	}
	for i := 0; i < len(hostname); i++ {
		c := hostname[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '.') {
			return true
		}
	}
	return false
}

// wholeRunes is text without the UTF-8 sequence its last bytes start and do not finish; text
// that ends on a whole rune, or is not UTF-8, is unchanged.
func wholeRunes(text string) string {
	for back := 1; back < utf8.UTFMax && back <= len(text); back++ {
		if start := len(text) - back; utf8.RuneStart(text[start]) {
			if !utf8.FullRuneInString(text[start:]) {
				return text[:start]
			}
			return text
		}
	}
	return text
}
