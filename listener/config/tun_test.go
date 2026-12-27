package config

import (
	"net/netip"
	"testing"
)

func TestTunEqualIncludesLoopbackAndExcludedPorts(t *testing.T) {
	base := Tun{Enable: true, RouteAddress: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}}
	cases := []Tun{
		{Enable: true, RouteAddress: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, LoopbackAddress: []netip.Addr{netip.MustParseAddr("127.0.0.1")}},
		{Enable: true, RouteAddress: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, ExcludeSrcPort: []uint16{443}},
		{Enable: true, RouteAddress: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, ExcludeSrcPortRange: []string{"1000:2000"}},
		{Enable: true, RouteAddress: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, ExcludeDstPort: []uint16{53}},
		{Enable: true, RouteAddress: []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, ExcludeDstPortRange: []string{"8000:9000"}},
	}
	for i, other := range cases {
		if base.Equal(other) {
			t.Fatalf("case %d: Tun.Equal ignored a changed field", i)
		}
	}
}
