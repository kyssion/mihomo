package inbound_test

import (
	"fmt"
	"net"
	"testing"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/listener/inbound"
)

func TestMultiPortListenerRollback(t *testing.T) {
	for _, proto := range []string{"shadowquic", "tuic"} {
		t.Run(proto, func(t *testing.T) {
			tnl := NewHttpTestTunnel()
			defer tnl.Close()
			one, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			two, err := net.ListenPacket("udp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			if one.LocalAddr().(*net.UDPAddr).Port > two.LocalAddr().(*net.UDPAddr).Port {
				one, two = two, one
			}
			defer two.Close()
			p1, p2 := one.LocalAddr().(*net.UDPAddr).Port, two.LocalAddr().(*net.UDPAddr).Port
			base := inbound.BaseOption{NameStr: proto, Listen: "127.0.0.1", Port: fmt.Sprintf("%d/%d", p1, p2)}
			var in C.InboundListener
			if proto == "tuic" {
				in, err = inbound.NewTuic(&inbound.TuicOption{BaseOption: base, Token: []string{userUUID}, Certificate: tlsCertificate, PrivateKey: tlsPrivateKey})
			} else {
				in, err = inbound.NewShadowQuic(&inbound.ShadowQuicOption{BaseOption: base, Users: []inbound.ShadowQuicUser{{Username: "test", Password: "local"}}, JLSUpstream: inbound.ShadowQuicJLSUpstream{Addr: "127.0.0.1:1"}})
			}
			if err != nil {
				t.Fatal(err)
			}
			one.Close()
			defer listener.CloseAllProxyListeners(tnl)
			listener.PatchInboundListeners(map[string]C.InboundListener{proto: in}, tnl, true)
			if listener.InboundListening(proto) {
				t.Fatal("registered partial listener")
			}
			two.Close()
			listener.PatchInboundListeners(map[string]C.InboundListener{proto: in}, tnl, true)
			if !listener.InboundListening(proto) {
				t.Fatal("retry failed after releasing occupied port")
			}
			listener.CloseAllProxyListeners(tnl)
			for _, addr := range []net.Addr{one.LocalAddr(), two.LocalAddr()} {
				again, err := net.ListenPacket("udp4", addr.String())
				if err != nil {
					t.Fatal(err)
				}
				again.Close()
			}
		})
	}
}
