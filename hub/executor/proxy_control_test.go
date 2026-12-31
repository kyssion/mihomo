package executor

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"testing"
	"time"

	"github.com/metacubex/mihomo/config"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

func parseTestConfig(t *testing.T, mixedPort int, mode string) *config.Config {
	t.Helper()
	raw := fmt.Sprintf("mixed-port: %d\nmode: %s\nlog-level: silent\nipv6: false\nrules:\n  - MATCH,DIRECT\n", mixedPort, mode)
	cfg, err := config.ParseWithService([]byte(raw), config.DefaultServiceConfig())
	if err != nil {
		t.Fatalf("ParseWithService: %v", err)
	}
	return cfg
}

func portListening(port int) bool {
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return true
	}
	_ = l.Close()
	return false
}

func assertPortListening(t *testing.T, port int, want bool) {
	t.Helper()
	if got := portListening(port); got != want {
		t.Fatalf("expected port %d listening=%v, got %v", port, want, got)
	}
}

func TestProxyPauseResumeAndPatch(t *testing.T) {
	t.Cleanup(func() {
		_ = SetProxyEnabled(false)
		mux.Lock()
		proxyPaused = false
		currentConfig = nil
		mux.Unlock()
	})

	p1 := freePort(t)
	ApplyConfig(parseTestConfig(t, p1, "rule"), true)
	assertPortListening(t, p1, true)
	if ProxyPaused() {
		t.Fatal("proxy should be running after ApplyConfig")
	}
	if g := GetGeneral(); g.MixedPort != p1 {
		t.Fatalf("expected mixed port %d, got %d", p1, g.MixedPort)
	}

	if err := SetProxyEnabled(false); err != nil {
		t.Fatalf("pause: %v", err)
	}
	if !ProxyPaused() {
		t.Fatal("proxy should be paused")
	}
	assertPortListening(t, p1, false)
	if g := GetGeneral(); g.MixedPort != p1 {
		t.Fatalf("expected desired mixed port %d while paused, got %d", p1, g.MixedPort)
	}

	// Applying a new config while paused updates desired config but does not
	// start listeners.
	p2 := freePort(t)
	ApplyConfig(parseTestConfig(t, p2, "global"), true)
	assertPortListening(t, p2, false)
	if g := GetGeneral(); g.MixedPort != p2 || g.Mode.String() != "global" {
		t.Fatalf("unexpected desired general while paused: mixed-port=%d mode=%s", g.MixedPort, g.Mode.String())
	}

	// Runtime patch while paused is retained for resume.
	p3 := freePort(t)
	if err := PatchGeneral(func(g *config.General) {
		g.MixedPort = p3
	}); err != nil {
		t.Fatalf("PatchGeneral: %v", err)
	}
	assertPortListening(t, p3, false)
	if g := GetGeneral(); g.MixedPort != p3 {
		t.Fatalf("expected patched mixed port %d while paused, got %d", p3, g.MixedPort)
	}

	if err := SetProxyEnabled(true); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if ProxyPaused() {
		t.Fatal("proxy should be running after resume")
	}
	assertPortListening(t, p3, true)
	assertPortListening(t, p2, false)

	// Pause and resume the same config again.
	if err := SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	assertPortListening(t, p3, false)
	if err := SetProxyEnabled(true); err != nil {
		t.Fatal(err)
	}
	assertPortListening(t, p3, true)

	// Runtime patch while running immediately updates listeners.
	p4 := freePort(t)
	if err := PatchGeneral(func(g *config.General) {
		g.MixedPort = p4
	}); err != nil {
		t.Fatal(err)
	}
	assertPortListening(t, p4, true)
	assertPortListening(t, p3, false)
}

func waitPortListening(t *testing.T, port int, want bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if portListening(port) == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for port %d listening=%v", port, want)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestProxyPauseResumeDNSListener(t *testing.T) {
	t.Cleanup(func() {
		_ = SetProxyEnabled(false)
		mux.Lock()
		proxyPaused = false
		currentConfig = nil
		mux.Unlock()
	})

	dnsPort := freePort(t)
	raw := fmt.Sprintf("mixed-port: 0\nlog-level: silent\ndns:\n  enable: true\n  listen: 127.0.0.1:%d\nrules:\n  - MATCH,DIRECT\n", dnsPort)
	cfg, err := config.ParseWithService([]byte(raw), config.DefaultServiceConfig())
	if err != nil {
		t.Fatalf("ParseWithService: %v", err)
	}
	ApplyConfig(cfg, true)
	waitPortListening(t, dnsPort, true)

	if err := SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, dnsPort, false)

	if err := SetProxyEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, dnsPort, true)

	if err := SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, dnsPort, false)
}

func TestProxyPauseResumeCustomListener(t *testing.T) {
	t.Cleanup(func() {
		_ = SetProxyEnabled(false)
		mux.Lock()
		proxyPaused = false
		currentConfig = nil
		mux.Unlock()
	})

	customPort := freePort(t)
	tunnelPort := freePort(t)
	raw := fmt.Sprintf(`mixed-port: 0
log-level: silent
listeners:
  - name: custom-http
    type: http
    listen: 127.0.0.1
    port: %d
tunnels:
  - network: [tcp]
    address: 127.0.0.1:%d
    target: 127.0.0.1:18086
    proxy: DIRECT
rules:
  - MATCH,DIRECT
`, customPort, tunnelPort)
	cfg, err := config.ParseWithService([]byte(raw), config.DefaultServiceConfig())
	if err != nil {
		t.Fatalf("ParseWithService: %v", err)
	}
	ApplyConfig(cfg, true)
	waitPortListening(t, customPort, true)
	waitPortListening(t, tunnelPort, true)

	if err := SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, customPort, false)
	waitPortListening(t, tunnelPort, false)

	if err := SetProxyEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, customPort, true)
	waitPortListening(t, tunnelPort, true)

	if err := SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, customPort, false)
	waitPortListening(t, tunnelPort, false)

	// Resume after the second pause too, making sure the listener slices were
	// cleared on Close and do not accumulate stale listeners.
	if err := SetProxyEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, customPort, true)
	waitPortListening(t, tunnelPort, true)
	if err := SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	waitPortListening(t, customPort, false)
	waitPortListening(t, tunnelPort, false)
}

func TestCloneGeneralPreservesInboundConfig(t *testing.T) {
	g := &config.General{
		Inbound: config.Inbound{
			MixedPort: 12345,
			Tun: LC.Tun{
				Enable:       true,
				DNSHijack:    []string{"0.0.0.0:53"},
				Inet4Address: []netip.Prefix{netip.MustParsePrefix("172.19.0.1/30")},
			},
			TuicServer: LC.TuicServer{
				Enable: true,
				Token:  []string{"a", "b"},
			},
			ShadowSocksConfig: "ss://test",
			VmessConfig:       "vmess://test",
		},
		Mode:     tunnel.Global,
		LogLevel: log.DEBUG,
		IPv6:     true,
	}
	clone := cloneGeneral(g)
	if clone == nil {
		t.Fatal("cloneGeneral returned nil")
	}
	if clone.MixedPort != 12345 || !clone.Tun.Enable || !clone.TuicServer.Enable ||
		len(clone.TuicServer.Token) != 2 || clone.ShadowSocksConfig != "ss://test" || clone.VmessConfig != "vmess://test" ||
		clone.Mode != tunnel.Global || clone.LogLevel != log.DEBUG || !clone.IPv6 {
		t.Fatalf("unexpected clone: %+v", clone)
	}
	if len(clone.Tun.DNSHijack) != 1 || clone.Tun.DNSHijack[0] != "0.0.0.0:53" || len(clone.Tun.Inet4Address) != 1 ||
		clone.Tun.Inet4Address[0] != netip.MustParsePrefix("172.19.0.1/30") {
		t.Fatalf("unexpected cloned tun: %+v", clone.Tun)
	}
	clone.Tun.DNSHijack[0] = "changed"
	clone.TuicServer.Token[0] = "changed"
	if g.Tun.DNSHijack[0] != "0.0.0.0:53" || g.TuicServer.Token[0] != "a" {
		t.Fatal("cloneGeneral did not deep copy slices")
	}
}

// Mixed binds TCP and UDP on the same port. A free TCP port alone may
// already be in use by an unrelated UDP test.
func reserveMixedPort(t *testing.T) (net.Listener, net.PacketConn) {
	t.Helper()
	for i := 0; i < 20; i++ {
		tcp, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		udp, err := net.ListenPacket("udp", tcp.Addr().String())
		if err == nil {
			t.Cleanup(func() {
				_ = tcp.Close()
				_ = udp.Close()
			})
			return tcp, udp
		}
		_ = tcp.Close()
	}
	t.Fatal("could not reserve both transports")
	return nil, nil
}

func TestResumeBusyPortAndRetry(t *testing.T) {
	for _, network := range []string{"tcp", "udp", "partial"} {
		t.Run(network, func(t *testing.T) {
			SetProxyEnabledInitial(false)
			t.Cleanup(func() {
				_ = SetProxyEnabled(false)
				SetProxyEnabledInitial(true)
				mux.Lock()
				currentConfig = nil
				mux.Unlock()
			})
			tcp, udp := reserveMixedPort(t)
			port := tcp.Addr().(*net.TCPAddr).Port
			release := tcp.Close
			if network == "udp" {
				_ = tcp.Close()
				release = udp.Close
			} else {
				_ = udp.Close()
			}
			cfg := parseTestConfig(t, port, "rule")
			if network == "partial" {
				cfg.General.Port = freePort(t)
			}
			ApplyConfig(cfg, true)
			err := SetProxyEnabled(true)
			status := GetProxyStatus()
			if network == "partial" {
				if err != nil || status.Status != "partial" || len(status.Failed) != 1 || len(status.Ready) != 1 {
					t.Fatalf("expected one running port and one blocked: %+v, %v", status, err)
				}
				if err := PatchGeneral(func(g *config.General) { g.IPv6 = true }); err != nil {
					t.Fatal(err)
				}
				if SnapshotGeneral().MixedPort != port || GetGeneral().MixedPort != port {
					t.Fatal("unrelated patch lost failed port")
				}
			} else if err == nil || !status.Paused || status.Enabled {
				t.Fatalf("failed startup did not roll back: %+v, %v", status, err)
			}
			if err := release(); err != nil {
				t.Fatal(err)
			}
			if err := SetProxyEnabled(true); err != nil {
				t.Fatal(err)
			}
			if s := GetProxyStatus(); s.Status != "ok" || !s.Enabled || len(s.Failed) > 0 {
				t.Fatalf("retry failed: %+v", s)
			}
			assertPortListening(t, port, true)
		})
	}
}

func setupPausedDNS(t *testing.T, port int, addr string) {
	t.Helper()
	SetProxyEnabledInitial(false)
	t.Cleanup(func() {
		_ = SetProxyEnabled(false)
		SetProxyEnabledInitial(true)
		mux.Lock()
		currentConfig = nil
		mux.Unlock()
	})
	raw := fmt.Sprintf("port: %d\nlog-level: silent\ndns:\n  enable: true\n  listen: %s\n  nameserver: [127.0.0.1:1]\nrules: ['MATCH,DIRECT']\n", port, addr)
	cfg, err := config.ParseWithService([]byte(raw), config.DefaultServiceConfig())
	if err != nil {
		t.Fatal(err)
	}
	ApplyConfig(cfg, true)
}

func TestFailedResumeReleasesDNS(t *testing.T) {
	busy, _ := reserveMixedPort(t)
	tcp, udp := reserveMixedPort(t)
	addr := tcp.Addr().String()
	tcp.Close()
	udp.Close()
	setupPausedDNS(t, busy.Addr().(*net.TCPAddr).Port, addr)
	for i := 0; i < 5; i++ {
		if err := SetProxyEnabled(true); err == nil || !ProxyPaused() {
			t.Fatalf("resume failed to pause: %v", err)
		}
		if _, _, _, ready := NetworkState(); ready {
			t.Fatal("DNS reported ready while paused")
		}
		tcp, err := net.Listen("tcp4", addr)
		if err != nil {
			t.Fatalf("TCP leaked on attempt %d: %v", i, err)
		}
		tcp.Close()
		udp, err := net.ListenPacket("udp4", addr)
		if err != nil {
			t.Fatalf("UDP leaked on attempt %d: %v", i, err)
		}
		udp.Close()
	}
}

func TestDNSStatusAndRetry(t *testing.T) {
	tcp, udp := reserveMixedPort(t)
	addr := tcp.Addr().String()
	setupPausedDNS(t, freePort(t), addr)
	check := func(failed int) {
		t.Helper()
		if err := SetProxyEnabled(true); err != nil {
			t.Fatal(err)
		}
		status := GetProxyStatus()
		_, _, _, ready := NetworkState()
		if len(status.Failed) != failed || ready != (failed == 0) || (failed > 0 && status.Status != "partial") {
			t.Fatalf("DNS ready=%v status=%+v, want %d failed", ready, status, failed)
		}
	}
	check(2)
	tcp.Close()
	check(1)
	udp.Close()
	check(0)
}
