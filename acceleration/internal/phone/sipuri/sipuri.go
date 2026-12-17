// Package sipuri reads a SIP address that a call can be transferred to, such as
// sips:queue@pbx.example.com. It is apart from package phone so that what phone imports, the
// 10DLC gate and the agent among them, can ask too.
package sipuri

import (
	"net"
	"regexp"
	"strings"
)

// Country is what a leg to a SIP address is recorded and priced under in place of a country,
// since a vendor prices it the same wherever the host is.
const Country = "SIP"

// MaxLength is the longest address a vendor takes: Twilio refuses a SIP URI over 255 characters
// (https://www.twilio.com/docs/voice/twiml/sip).
const MaxLength = 255

var (
	// user is the user part, in the characters RFC 3261 allows unescaped and with none of the
	// marks that start a password, a port, a parameter or a header.
	user = regexp.MustCompile(`^[A-Za-z0-9\-_.!~*'()&=+$,/]+$`)
	// hostName is a DNS name with a top-level label of letters, so a number such as 10.0.0.5
	// is never read as a name.
	hostName = regexp.MustCompile(`^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$`)
)

// Is reports whether to is written as a SIP address, good or not. A phone number never is.
func Is(to string) bool {
	lower := strings.ToLower(strings.TrimSpace(to))
	return strings.HasPrefix(lower, "sip:") || strings.HasPrefix(lower, "sips:")
}

// Problem says what is wrong with address for a caller to fix, or "" when a vendor may dial it.
// A host must be a name, since an IP address could reach a private network.
func Problem(address string) string {
	const example = "for example sips:queue@pbx.example.com"
	if len(address) > MaxLength {
		return "must be a SIP address of 255 characters or fewer"
	}
	_, rest, ok := scheme(address)
	if !ok {
		return "must be a SIP address that starts with sip: or sips:, " + example
	}
	if strings.ContainsAny(rest, ";?") {
		return "must not have parameters or headers: use sips: for TLS"
	}
	name, host, found := strings.Cut(rest, "@")
	if !found || !user.MatchString(name) || host == "" {
		return "must be a SIP address with a user and a host, " + example
	}
	if strings.HasPrefix(host, "[") || net.ParseIP(host) != nil {
		return "must name a host, not an IP address, " + example
	}
	if strings.Contains(host, ":") {
		return "must not have a port"
	}
	if !hostName.MatchString(host) {
		return "must be a SIP address with a host name such as pbx.example.com"
	}
	return ""
}

// Dialed is what a vendor is asked to dial for to. A sips: address is sent as sip: over TLS,
// since that is how Twilio and Telnyx write TLS (https://www.twilio.com/docs/voice/twiml/sip).
// Anything else is returned as it is.
func Dialed(to string) string {
	secure, rest, ok := scheme(to)
	switch {
	case !ok:
		return to
	case secure:
		return "sip:" + rest + ";transport=tls"
	default:
		return "sip:" + rest
	}
}

// Secure reports whether to is a sips: address.
func Secure(to string) bool {
	secure, _, ok := scheme(to)
	return ok && secure
}

// scheme splits address after its sip: or sips:, which it reads in any letter case.
func scheme(address string) (secure bool, rest string, ok bool) {
	lower := strings.ToLower(address)
	switch {
	case strings.HasPrefix(lower, "sips:"):
		return true, address[len("sips:"):], true
	case strings.HasPrefix(lower, "sip:"):
		return false, address[len("sip:"):], true
	}
	return false, "", false
}
