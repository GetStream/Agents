package sandbox

import (
	"testing"

	"github.com/stretchr/testify/suite"
)

type NetworkEntrySuite struct {
	suite.Suite
}

func TestNetworkEntrySuite(t *testing.T) {
	suite.Run(t, new(NetworkEntrySuite))
}

// refusedRange checks that RangeProblem refuses entry with a text that contains want.
func (s *NetworkEntrySuite) refusedRange(entry, want string) {
	s.T().Helper()
	s.Contains(RangeProblem(entry), want, entry)
}

// refusedDomain checks that DomainProblem refuses entry with a text that contains want.
func (s *NetworkEntrySuite) refusedDomain(entry, want string) {
	s.T().Helper()
	s.Contains(DomainProblem(entry), want, entry)
}

func (s *NetworkEntrySuite) TestAPublicRangeIsAllowed() {
	s.Empty(RangeProblem("203.0.113.0/24"))
	s.Empty(RangeProblem("8.8.8.8/32"))
	s.Empty(RangeProblem("11.0.0.0/8"))
	s.Empty(RangeProblem("2001:db8::/32"))
	s.Empty(RangeProblem("2600::/16"))
}

func (s *NetworkEntrySuite) TestARangeOfEveryAddressIsRefused() {
	s.refusedRange("0.0.0.0/0", "is wider than /8")
	s.refusedRange("::/0", "is wider than /16")
}

func (s *NetworkEntrySuite) TestAPublicRangeWiderThanTheLeastPrefixIsRefused() {
	s.refusedRange("32.0.0.0/3", "is wider than /8")
	s.refusedRange("16.0.0.0/7", "is wider than /8")
	s.refusedRange("2000::/3", "is wider than /16")
	s.refusedRange("2600::/15", "is wider than /16")
}

func (s *NetworkEntrySuite) TestAPrivateRangeIsRefused() {
	s.refusedRange("10.0.0.0/8", "the private range 10.0.0.0/8")
	s.refusedRange("172.16.5.0/24", "the private range 172.16.0.0/12")
	s.refusedRange("192.168.1.1/32", "the private range 192.168.0.0/16")
	s.refusedRange("fd00::/16", "the private range fc00::/7")
}

func (s *NetworkEntrySuite) TestALoopbackLinkLocalSharedOrUnspecifiedRangeIsRefused() {
	s.refusedRange("127.0.0.1/32", "the loopback range")
	s.refusedRange("::1/128", "the loopback range")
	s.refusedRange("169.254.169.254/32", "the link-local range")
	s.refusedRange("fe80::/64", "the link-local range")
	s.refusedRange("100.64.0.0/16", "the shared (CGNAT) range")
	s.refusedRange("0.0.0.0/32", "the unspecified range")
	s.refusedRange("::/128", "the unspecified range")
}

func (s *NetworkEntrySuite) TestARangeIsRefusedForAPrivateRangeItIncludesNotOnlyForItsFirstAddress() {
	s.refusedRange("192.0.0.0/8", "the private range 192.168.0.0/16")
	s.refusedRange("172.0.0.0/8", "the private range 172.16.0.0/12")
	s.refusedRange("100.0.0.0/8", "the shared (CGNAT) range")
}

func (s *NetworkEntrySuite) TestAnIPv4MappedRangeIsRefused() {
	s.refusedRange("::ffff:10.0.0.0/104", "IPv4-mapped")
	s.refusedRange("::ffff:203.0.113.0/120", "IPv4-mapped")
	s.refusedRange("::ffff:0.0.0.0/88", "IPv4-mapped")
	s.refusedRange("::fffe:0:0/95", "IPv4-mapped")
	s.Empty(RangeProblem("::ff00:0:0/95"), "a range beside the mapped addresses holds none of them")
	s.refusedRange("::/64", "IPv4-mapped")
}

func (s *NetworkEntrySuite) TestAnEntryThatIsNotARangeIsRefused() {
	s.refusedRange("203.0.113.0", "is not a CIDR range")
	s.refusedRange("example.com", "is not a CIDR range")
}

func (s *NetworkEntrySuite) TestAHostOrAWildcardDomainIsAllowed() {
	s.Empty(DomainProblem("api.example.org"))
	s.Empty(DomainProblem("*.example.org"))
	s.Empty(DomainProblem("API.Example.org"))
	s.Empty(DomainProblem("example.co.uk"))
	s.Empty(DomainProblem("*.example.co.uk"))
	s.Empty(DomainProblem("example.com."))
}

func (s *NetworkEntrySuite) TestAProviderSuffixIsAllowed() {
	s.Empty(DomainProblem("*.github.io"))
}

func (s *NetworkEntrySuite) TestEveryDomainIsRefused() {
	s.refusedDomain("*", "covers every domain")
}

func (s *NetworkEntrySuite) TestATopLevelDomainOrAPublicSuffixIsRefused() {
	s.refusedDomain("*.com", "covers a whole top-level domain")
	s.refusedDomain("*.co.uk", "covers a whole top-level domain")
	s.refusedDomain("*.COM", "covers a whole top-level domain")
	s.refusedDomain("com", "is a top-level domain")
	s.refusedDomain("co.uk", "is a top-level domain")
	s.refusedDomain("*.internal", "covers a whole top-level domain")
}

func (s *NetworkEntrySuite) TestADomainWithAPortASchemeOrAPathIsRefused() {
	s.refusedDomain("example.com:8443", "is not a domain")
	s.refusedDomain("https://example.com", "is not a domain")
	s.refusedDomain("https:example.com", "is not a domain")
	s.refusedDomain("example.com/api", "is not a domain")
	s.refusedDomain("user@example.com", "is not a domain")
}

func (s *NetworkEntrySuite) TestAWildcardThatIsNotTheFirstLabelIsRefused() {
	s.refusedDomain("api.*.example.com", "has a * that is not the first label")
	s.refusedDomain("*example.com", "has a * that is not the first label")
}

func (s *NetworkEntrySuite) TestAnAddressIsRefusedAsADomain() {
	s.refusedDomain("203.0.113.7", "is an IP address")
	s.refusedDomain("[2001:db8::1]", "is an IP address")
}

func (s *NetworkEntrySuite) TestAnAllowListOfEveryAddressReachesTheWholeNetwork() {
	s.True(Config{NetworkAllowList: []string{"0.0.0.0/0"}}.ReachesTheWholeNetwork())
	s.True(Config{NetworkAllowList: []string{"203.0.113.0/24", "::/0"}}.ReachesTheWholeNetwork())
	s.True(Config{NetworkAllowList: []string{"32.0.0.0/3"}}.ReachesTheWholeNetwork())
	s.True(Config{NetworkAllowList: []string{"::ffff:0.0.0.0/96"}}.ReachesTheWholeNetwork())
	s.True(Config{NetworkAllowList: []string{"::ffff:0.0.0.0/88"}}.ReachesTheWholeNetwork())
	s.True(Config{AllowedDomains: []string{"*"}}.ReachesTheWholeNetwork())
	s.True(Config{AllowedDomains: []string{"*.com"}}.ReachesTheWholeNetwork())
	s.True(Config{AllowedDomains: []string{"api.example.org", "*.co.uk"}}.ReachesTheWholeNetwork())
}

func (s *NetworkEntrySuite) TestANarrowAllowListDoesNotReachTheWholeNetwork() {
	s.False(Config{NetworkAllowList: []string{"203.0.113.0/24", "10.0.0.0/8"}}.ReachesTheWholeNetwork())
	s.False(Config{AllowedDomains: []string{"*.example.org", "com"}}.ReachesTheWholeNetwork())
	s.False(Config{Network: true}.ReachesTheWholeNetwork())
	s.False(Config{AllowedDomains: []string{"*.", "*..", "*.com:443"}}.ReachesTheWholeNetwork(), "an entry that is no domain names no top-level domain")
}
