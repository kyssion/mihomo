package shadowquic

import (
	"net/netip"
	"testing"
)

func TestDialQuicBindAddress(t *testing.T) {
	for _, tc := range []struct{ remote, local string }{
		{"127.0.0.1:443", "127.0.0.1:0"},
		{"[::1]:443", "[::1]:0"},
		{"[::ffff:127.0.0.1]:443", "127.0.0.1:0"},
		{"192.0.2.1:443", ""},
		{"[2001:db8::1]:443", ""},
	} {
		t.Run(tc.remote, func(t *testing.T) {
			remote := netip.MustParseAddrPort(tc.remote)
			if got := quicLocalAddress(remote.Addr()); got != tc.local {
				t.Fatalf("local address = %q, want %q", got, tc.local)
			}
		})
	}
}
