package sandbox

import (
	"fmt"
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// The widest ranges a network allow list may name. A wider range is a share of all public
// addresses rather than the addresses of the hosts that the code uses, so it is taken as the
// whole network.
const (
	MinIPv4PrefixBits = 8
	MinIPv6PrefixBits = 16
)

// specialRange is an address range that is not on the public internet.
type specialRange struct {
	prefix netip.Prefix
	kind   string
}

// specialRanges are the ranges an allow list must not include: the private, loopback,
// link-local, shared (CGNAT), unspecified and multicast ranges of IPv4 and IPv6, and the
// reserved IPv4 ranges. An allow list entry that includes one would reach the provider's own
// network or the sandbox host rather than a public host.
var specialRanges = []specialRange{
	{netip.MustParsePrefix("0.0.0.0/8"), "unspecified"},
	{netip.MustParsePrefix("10.0.0.0/8"), "private"},
	{netip.MustParsePrefix("100.64.0.0/10"), "shared (CGNAT)"},
	{netip.MustParsePrefix("127.0.0.0/8"), "loopback"},
	{netip.MustParsePrefix("169.254.0.0/16"), "link-local"},
	{netip.MustParsePrefix("172.16.0.0/12"), "private"},
	{netip.MustParsePrefix("192.168.0.0/16"), "private"},
	{netip.MustParsePrefix("224.0.0.0/4"), "multicast"},
	{netip.MustParsePrefix("240.0.0.0/4"), "reserved"},
	{netip.MustParsePrefix("::/128"), "unspecified"},
	{netip.MustParsePrefix("::1/128"), "loopback"},
	{netip.MustParsePrefix("fc00::/7"), "private"},
	{netip.MustParsePrefix("fe80::/10"), "link-local"},
	{netip.MustParsePrefix("ff00::/8"), "multicast"},
}

// RangeProblem says what is wrong with an entry of a network allow list, or "" when it is a
// public CIDR range. The text completes a sentence that names the entry.
func RangeProblem(entry string) string {
	prefix, err := netip.ParsePrefix(entry)
	if err != nil {
		return "is not a CIDR range"
	}
	if prefix.Addr().Is4() && prefix.Bits() < MinIPv4PrefixBits || prefix.Addr().Is6() && prefix.Bits() < MinIPv6PrefixBits {
		least := MinIPv4PrefixBits
		if prefix.Addr().Is6() {
			least = MinIPv6PrefixBits
		}
		return fmt.Sprintf("is wider than /%d: set the ranges of the hosts that the code uses", least)
	}
	// The mapped range is tested on the prefix as parsed and by overlap, since masking a
	// prefix shorter than /96 clears the ffff that marks an address as mapped.
	if prefix.Addr().Is4In6() || prefix.Masked().Overlaps(mappedRange) {
		return fmt.Sprintf("includes IPv4-mapped addresses (%s): write the range as an IPv4 range", mappedRange)
	}
	prefix = prefix.Masked()
	for _, special := range specialRanges {
		if prefix.Overlaps(special.prefix) {
			return fmt.Sprintf("includes the %s range %s: set only public ranges", special.kind, special.prefix)
		}
	}
	return ""
}

// mappedRange holds the IPv4-mapped IPv6 addresses, each of which reaches an IPv4 address.
var mappedRange = netip.MustParsePrefix("::ffff:0:0/96")

// wideRange reports whether a masked prefix is wider than an allow list may name. An
// IPv4-mapped IPv6 range is measured as the IPv4 range it maps, and a range that holds every
// mapped address holds every IPv4 address.
func wideRange(prefix netip.Prefix) bool {
	if prefix.Bits() <= mappedRange.Bits() && prefix.Overlaps(mappedRange) {
		return true
	}
	if prefix.Addr().Is4In6() {
		return prefix.Bits()-96 < MinIPv4PrefixBits
	}
	if prefix.Addr().Is4() {
		return prefix.Bits() < MinIPv4PrefixBits
	}
	return prefix.Bits() < MinIPv6PrefixBits
}

// DomainProblem says what is wrong with an entry of allowed_domains, or "" when it is a host
// name, or *. and a domain. The text completes a sentence that names the entry.
func DomainProblem(entry string) string {
	if entry == "*" {
		return "covers every domain: set the domains that the code uses"
	}
	name, wildcard := strings.CutPrefix(entry, "*.")
	name = strings.TrimSuffix(name, ".")
	if isAddress(name) {
		return "is an IP address: set a domain, or set the range in network_allow_list"
	}
	if strings.Contains(name, "*") {
		return "has a * that is not the first label: set *. and a domain, such as *.example.com"
	}
	if !hostName(name) {
		return "is not a domain: set only the host name, with no scheme, port or path"
	}
	if publicSuffix(name) {
		if wildcard {
			return "covers a whole top-level domain: set a domain under it"
		}
		return "is a top-level domain: set a domain under it"
	}
	return ""
}

// hostName reports whether name is a DNS name: labels of 1 to 63 letters, digits, hyphens and
// underscores, with no hyphen at either end.
func hostName(name string) bool {
	if name == "" || len(name) > 253 {
		return false
	}
	for label := range strings.SplitSeq(name, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
				return false
			}
		}
	}
	return true
}

// publicSuffix reports whether name is a top-level domain or another public suffix under which
// anyone can register a domain, such as com or co.uk. Only the suffixes of the ICANN section
// of the list count, so a provider's suffix such as github.io can still be allowed. A name of
// one label also counts, since the list's default rule makes every unlisted top-level domain a
// public suffix.
func publicSuffix(name string) bool {
	name = strings.ToLower(name)
	suffix, icann := publicsuffix.PublicSuffix(name)
	return suffix == name && (icann || !strings.Contains(name, "."))
}

// isAddress reports whether name is an IP address, with or without brackets.
func isAddress(name string) bool {
	_, err := netip.ParseAddr(strings.Trim(name, "[]"))
	return err == nil
}

// ReachesTheWholeNetwork reports whether an allow list of c reaches about as much as Network
// alone: a range wider than MinIPv4PrefixBits or MinIPv6PrefixBits, a domain of *, or *. and a
// top-level domain.
func (c Config) ReachesTheWholeNetwork() bool {
	for _, entry := range c.NetworkAllowList {
		if prefix, err := netip.ParsePrefix(entry); err == nil && wideRange(prefix.Masked()) {
			return true
		}
	}
	for _, entry := range c.AllowedDomains {
		if entry == "*" {
			return true
		}
		name, wildcard := strings.CutPrefix(entry, "*.")
		name = strings.TrimSuffix(name, ".")
		if wildcard && hostName(name) && publicSuffix(name) {
			return true
		}
	}
	return false
}
