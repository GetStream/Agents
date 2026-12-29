package chatbridge

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
)

// An IPv4-mapped range is the IPv4 range it maps; any other range is itself.
func TestUnmappedIsTheIPv4RangeAMappedRangeMaps(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"::ffff:127.0.0.0/104": "127.0.0.0/8",
		"::ffff:10.1.0.0/112":  "10.1.0.0/16",
		"::ffff:0.0.0.0/96":    "0.0.0.0/0",
		"::ffff:1.2.3.4/128":   "1.2.3.4/32",
		"::ffff:0:0/95":        "::ffff:0:0/95",
		"10.0.0.0/8":           "10.0.0.0/8",
	} {
		require.Equal(t, netip.MustParsePrefix(want).Masked(), unmapped(netip.MustParsePrefix(in)).Masked(), in)
	}
}
