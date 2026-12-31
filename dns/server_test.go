package dns

import (
	"context"
	"net"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter/inbound"
	D "github.com/miekg/dns"
)

type testDNSService int

func (testDNSService) ServeMsg(_ context.Context, m *D.Msg) (*D.Msg, error) {
	return new(D.Msg).SetReply(m), nil
}

func reserveDNSPort(t *testing.T) (net.Listener, net.PacketConn) {
	t.Helper()
	for i := 0; i < 20; i++ {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		u, err := net.ListenPacket("udp4", l.Addr().String())
		if err == nil {
			t.Cleanup(func() { l.Close(); u.Close() })
			return l, u
		}
		l.Close()
	}
	t.Fatal("cannot reserve TCP and UDP on the same port")
	return nil, nil
}

func TestDNSRetryAndImmediateStop(t *testing.T) {
	l, u := reserveDNSPort(t)
	addr := l.Addr().String()
	lc := inbound.NewListenConfig()
	defer ReCreateServer("", nil, nil)
	check := func(wantTCP, wantUDP bool) {
		t.Helper()
		ReCreateServer(addr, lc, testDNSService(1))
		if tcp, udp := ListenerStatus(addr); tcp != wantTCP || udp != wantUDP {
			t.Fatalf("TCP/UDP ready=%t/%t, want %t/%t", tcp, udp, wantTCP, wantUDP)
		}
	}
	check(false, false)
	l.Close()
	check(true, false)
	first := server.tcpServer
	u.Close()
	check(true, true)
	if server.tcpServer != first {
		t.Fatal("retry replaced the healthy TCP listener")
	}
	ReCreateServer("", nil, nil)
	for i := 0; i < 10; i++ {
		check(true, true)
		ReCreateServer("", nil, nil)
	}
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	u, err = net.ListenPacket("udp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
}

func TestConcurrentDNSServiceReload(t *testing.T) {
	l, u := reserveDNSPort(t)
	addr := l.Addr().String()
	l.Close()
	u.Close()
	lc := inbound.NewListenConfig()
	ReCreateServer(addr, lc, testDNSService(1))
	defer ReCreateServer("", nil, nil)
	q := new(D.Msg).SetQuestion("review.test.", D.TypeA)
	c := D.Client{Timeout: time.Second}
	if _, _, err := c.Exchange(q, addr); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			ReCreateServer(addr, lc, testDNSService(i))
		}
	}()
	for i := 0; i < 30; i++ {
		if _, _, err := c.Exchange(q, addr); err != nil {
			t.Error(err)
			break
		}
	}
	<-done
}
