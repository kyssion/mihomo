package executor

import (
	"testing"

	snifferPkg "github.com/metacubex/mihomo/component/sniffer"
	"github.com/metacubex/mihomo/config"
	snifferTypes "github.com/metacubex/mihomo/constant/sniffer"
	"github.com/metacubex/mihomo/tunnel"
)

func TestRuntimeSnifferToggle(t *testing.T) {
	t.Cleanup(func() {
		_ = SetProxyEnabled(false)
		tunnel.SetSniffing(false)
		mux.Lock()
		proxyPaused = false
		currentConfig = nil
		mux.Unlock()
	})

	cfg, err := config.ParseWithService([]byte("mixed-port: 0\nlog-level: silent\nrules:\n  - MATCH,DIRECT\n"), config.DefaultServiceConfig())
	if err != nil {
		t.Fatalf("ParseWithService: %v", err)
	}
	ApplyConfig(cfg, true)
	if tunnel.IsSniffing() || GetGeneral().Sniffing {
		t.Fatal("sniffing should be disabled by default")
	}

	if err := PatchGeneral(func(g *config.General) { g.Sniffing = true }); err != nil {
		t.Fatal(err)
	}
	if !tunnel.IsSniffing() || !GetGeneral().Sniffing {
		t.Fatal("sniffing should be enabled after runtime patch")
	}

	if err := PatchGeneral(func(g *config.General) { g.Sniffing = false }); err != nil {
		t.Fatal(err)
	}
	if tunnel.IsSniffing() || GetGeneral().Sniffing {
		t.Fatal("sniffing should be disabled after runtime patch")
	}
}

func TestBuildRuntimeSnifferConfig(t *testing.T) {
	effective := buildRuntimeSnifferConfig(nil)
	if !effective.Enable || len(effective.Sniffers) != 3 ||
		effective.Sniffers[snifferTypes.TLS].OverrideDest == false ||
		effective.Sniffers[snifferTypes.HTTP].OverrideDest == false ||
		effective.Sniffers[snifferTypes.QUIC].OverrideDest == false ||
		!effective.ForceDnsMapping || !effective.ParsePureIp {
		t.Fatalf("unexpected default effective sniffer config: %+v", effective)
	}
	dispatcher, err := snifferPkg.NewDispatcher(effective)
	if err != nil || !dispatcher.Enable() {
		t.Fatalf("default dispatcher is not usable: dispatcher=%v err=%v", dispatcher, err)
	}

	custom := &snifferPkg.Config{
		Enable: false,
		Sniffers: map[snifferTypes.Type]snifferPkg.SnifferConfig{
			snifferTypes.TLS: {OverrideDest: false},
		},
	}
	inherited := buildRuntimeSnifferConfig(custom)
	if !inherited.Enable || len(inherited.Sniffers) != 1 || inherited.Sniffers[snifferTypes.TLS].OverrideDest {
		t.Fatalf("custom sniffer config was not preserved: %+v", inherited)
	}
	if custom.Enable {
		t.Fatal("original sniffer config was mutated")
	}
}
