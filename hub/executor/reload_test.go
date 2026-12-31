package executor

import (
	"context"
	"fmt"
	"testing"

	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	D "github.com/miekg/dns"
)

func TestIPv6PatchMatchesReload(t *testing.T) {
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(t.TempDir())
	SetProxyEnabledInitial(true)
	defer func() { _ = SetProxyEnabled(false); SetProxyEnabledInitial(true); currentConfig = nil }()
	apply := func(enabled, dnsIPv6 bool) {
		cfg, err := config.Parse([]byte(fmt.Sprintf("ipv6: %t\nlog-level: silent\ndns:\n  enable: true\n  ipv6: %t\n  use-hosts: false\n  nameserver: ['rcode://name_error']\n", enabled, dnsIPv6)))
		if err != nil {
			t.Fatal(err)
		}
		if err := ApplyConfig(cfg, true); err != nil {
			t.Fatal(err)
		}
	}
	ask := func() int {
		m, err := resolver.Current().DefaultService.ServeMsg(context.Background(), new(D.Msg).SetQuestion("sample.test.", D.TypeAAAA))
		if err != nil {
			t.Fatal(err)
		}
		return m.Rcode
	}
	apply(false, true)
	before := ask()
	if err := PatchGeneral(func(g *config.General) { g.IPv6 = true }); err != nil {
		t.Fatal(err)
	}
	after := ask()
	state := GetGeneral().IPv6
	apply(true, true)
	full := ask()
	if before != D.RcodeSuccess || full != D.RcodeNameError {
		t.Fatal("bad control groups", before, full)
	}
	if !state || after != full {
		t.Errorf("reported ipv6=%v, before=%d patched=%d reloaded=%d", state, before, after, full)
	}
	if err := PatchGeneral(func(g *config.General) { g.IPv6 = false }); err != nil {
		t.Fatal(err)
	}
	if ask() != before {
		t.Fatal("AAAA still enabled after disabling IPv6")
	}
	apply(false, false)
	if err := PatchGeneral(func(g *config.General) { g.IPv6 = true }); err != nil {
		t.Fatal(err)
	}
	if ask() != before {
		t.Fatal("global IPv6 bypassed the DNS override")
	}
}

func TestRenameListenerOnSamePort(t *testing.T) {
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(t.TempDir())
	SetProxyEnabledInitial(true)
	defer func() { _ = SetProxyEnabled(false); SetProxyEnabledInitial(true); currentConfig = nil }()
	port := freePort(t)
	apply := func(name string) {
		cfg, err := config.Parse([]byte(fmt.Sprintf("log-level: silent\nlisteners:\n  - name: %s\n    type: http\n    listen: 127.0.0.1\n    port: %d\n", name, port)))
		if err != nil {
			t.Fatal(err)
		}
		if err := ApplyConfig(cfg, true); err != nil {
			t.Fatal(err)
		}
	}
	apply("one")
	assertPortListening(t, port, true)
	apply("two")
	if !portListening(port) || GetProxyStatus().Status != "ok" {
		t.Errorf("status after rename=%+v listening=%v", GetProxyStatus(), portListening(port))
	}
}

func TestListenerPortSwap(t *testing.T) {
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(t.TempDir())
	SetProxyEnabledInitial(true)
	defer func() { _ = SetProxyEnabled(false); SetProxyEnabledInitial(true); currentConfig = nil }()
	apply := func(p, q int) {
		cfg, err := config.Parse([]byte(fmt.Sprintf("log-level: silent\nlisteners:\n  - {name: one, type: http, listen: 127.0.0.1, port: %d}\n  - {name: two, type: http, listen: 127.0.0.1, port: %d}\n", p, q)))
		if err != nil {
			t.Fatal(err)
		}
		if err = ApplyConfig(cfg, true); err != nil {
			t.Fatal(err)
		}
		assertPortListening(t, p, true)
		assertPortListening(t, q, true)
	}
	p, q := freePort(t), freePort(t)
	for q == p {
		q = freePort(t)
	}
	apply(p, q)
	apply(q, p)
}
