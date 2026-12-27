package route

import (
	"testing"

	"github.com/metacubex/mihomo/component/process"
	"github.com/metacubex/mihomo/config"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
)

func TestNormalizeJSONNumbers(t *testing.T) {
	normalized := normalizeJSONNumbers(map[string]any{
		"port": float64(7890),
		"nested": map[string]any{
			"ports": []any{float64(80), float64(443)},
			"ratio": 1.5,
		},
	}).(map[string]any)
	if normalized["port"] != 7890 {
		t.Fatalf("expected int port 7890, got %#v", normalized["port"])
	}
	nested := normalized["nested"].(map[string]any)
	ports := nested["ports"].([]any)
	if ports[0] != 80 || ports[1] != 443 {
		t.Fatalf("expected nested int ports, got %#v", ports)
	}
	if nested["ratio"] != 1.5 {
		t.Fatalf("non-integer floats should be kept, got %#v", nested["ratio"])
	}
}

func TestUpdateServiceOverrides(t *testing.T) {
	svc := config.DefaultServiceConfig()
	svc.FollowSource = []string{"dns", "sniffer", "hosts", "unified-delay"}
	unifiedDelay := true
	update := &serviceOverridesUpdate{
		UnifiedDelay: &unifiedDelay,
		DNS: &config.RawDNS{
			Enable:     true,
			NameServer: []string{"1.1.1.1"},
		},
		Sniffer: &config.RawSniffer{
			Enable: true,
			Sniff: map[string]config.RawSniffingConfig{
				"TLS": {Ports: []string{"443"}},
			},
		},
		Hosts: &map[string]any{"example.com": "1.2.3.4"},
		Listeners: &[]map[string]any{
			{
				"type": "mixed",
				"name": "extra",
				"port": float64(7891),
			},
		},
	}
	if err := updateServiceOverrides(svc, update); err != nil {
		t.Fatalf("updateServiceOverrides: %v", err)
	}
	if svc.UnifiedDelay == nil || !*svc.UnifiedDelay || svc.IsFollowingSource("unified-delay") {
		t.Fatalf("unified-delay override not applied/cleared: %+v", svc)
	}
	if svc.DNS == nil || svc.DNS.NameServer[0] != "1.1.1.1" || svc.IsFollowingSource("dns") {
		t.Fatalf("dns override not applied/cleared: %+v", svc.DNS)
	}
	if svc.Sniffer == nil || !svc.Sniffer.Enable || svc.SnifferEnabled == nil || !*svc.SnifferEnabled ||
		svc.IsFollowingSource("sniffer") || svc.IsFollowingSource("sniffer-enabled") {
		t.Fatalf("sniffer override not applied/cleared: %+v / %+v", svc.Sniffer, svc.SnifferEnabled)
	}
	if svc.Listeners == nil || len(*svc.Listeners) != 1 || (*svc.Listeners)[0]["port"] != 7891 {
		t.Fatalf("listener numbers were not normalized: %#v", svc.Listeners)
	}
	if svc.Hosts == nil || (*svc.Hosts)["example.com"] != "1.2.3.4" {
		t.Fatalf("hosts override not applied: %#v", svc.Hosts)
	}

	reset := &serviceOverridesUpdate{Reset: []string{"dns", "sniffer", "hosts"}}
	if err := updateServiceOverrides(svc, reset); err != nil {
		t.Fatalf("reset overrides: %v", err)
	}
	if svc.DNS != nil || svc.Sniffer != nil || svc.SnifferEnabled != nil || svc.Hosts != nil {
		t.Fatalf("reset did not clear overrides: %+v", svc)
	}
	for _, key := range []string{"dns", "sniffer", "sniffer-enabled", "hosts"} {
		if !svc.IsFollowingSource(key) {
			t.Fatalf("expected %s to follow source: %+v", key, svc.FollowSource)
		}
	}

	if err := updateServiceOverrides(svc, &serviceOverridesUpdate{Reset: []string{"unknown-key"}}); err == nil {
		t.Fatal("expected unknown reset key to fail")
	}

	invalidTunnel := &serviceOverridesUpdate{Tunnels: &[]LC.Tunnel{{
		Network: []string{"sctp"},
		Address: "127.0.0.1:6666",
		Target:  "example.com:443",
	}}}
	if err := updateServiceOverrides(svc, invalidTunnel); err == nil {
		t.Fatal("expected invalid tunnel network to be rejected")
	}
	invalidTarget := &serviceOverridesUpdate{Tunnels: &[]LC.Tunnel{{
		Network: []string{"tcp"},
		Address: "127.0.0.1:6666",
		Target:  "missing-port",
	}}}
	if err := updateServiceOverrides(svc, invalidTarget); err == nil {
		t.Fatal("expected invalid tunnel target to be rejected")
	}
	validTunnel := &serviceOverridesUpdate{Tunnels: &[]LC.Tunnel{{
		Network: []string{"tcp", "udp"},
		Address: " 127.0.0.1:6666 ",
		Target:  "example.com:443",
		Proxy:   " DIRECT ",
	}}}
	if err := updateServiceOverrides(svc, validTunnel); err != nil {
		t.Fatalf("valid tunnel update failed: %v", err)
	}
	if svc.Tunnels == nil || len(*svc.Tunnels) != 1 {
		t.Fatalf("tunnel override not stored: %#v", svc.Tunnels)
	}
	tunnel := (*svc.Tunnels)[0]
	if tunnel.Address != "127.0.0.1:6666" || tunnel.Proxy != "DIRECT" || len(tunnel.Network) != 2 {
		t.Fatalf("tunnel was not normalized: %+v", tunnel)
	}
}

func TestPersistLocalOverridesClearsFollowSourceMarkers(t *testing.T) {
	svc := config.DefaultServiceConfig()
	svc.FollowSource = []string{
		"mode", "log-level", "mixed-port", "tun", "sniffer", "sniffer-enabled",
		"allow-lan", "tcp-concurrent", "find-process-mode", "interface-name",
	}
	mode := tunnel.Direct
	logLevel := log.INFO
	mixedPort := 17892
	allowLan := true
	snifferEnabled := true
	tcpConcurrent := true
	findMode := process.FindProcessAlways
	iface := "utun9"
	effective := &config.General{
		Mode:            mode,
		LogLevel:        logLevel,
		TCPConcurrent:   tcpConcurrent,
		FindProcessMode: findMode,
		Interface:       iface,
	}
	effective.MixedPort = mixedPort
	effective.AllowLan = allowLan
	effective.Sniffing = snifferEnabled
	patch := &configSchema{
		Mode:            &mode,
		LogLevel:        &logLevel,
		MixedPort:       &mixedPort,
		AllowLan:        &allowLan,
		Sniffing:        &snifferEnabled,
		TcpConcurrent:   &tcpConcurrent,
		FindProcessMode: &findMode,
		InterfaceName:   &iface,
		Tun:             &tunSchema{Enable: ptr(false)},
	}
	persistLocalOverrides(svc, patch, effective)
	for _, key := range svc.FollowSource {
		switch key {
		case "mode", "log-level", "mixed-port", "tun", "sniffer-enabled", "allow-lan",
			"tcp-concurrent", "find-process-mode", "interface-name":
			t.Fatalf("patched field %s should no longer follow source: %+v", key, svc.FollowSource)
		}
	}
	if svc.Mode == nil || svc.Mode.String() != "direct" || svc.MixedPort == nil || *svc.MixedPort != 17892 {
		t.Fatalf("persisted overrides missing: %+v", svc)
	}
	if svc.SnifferEnabled == nil || !*svc.SnifferEnabled {
		t.Fatalf("sniffer toggle override not persisted: %+v", svc.SnifferEnabled)
	}
	if !svc.IsFollowingSource("sniffer") {
		// Keeping "sniffer" follow-source is allowed (and expected when no
		// detailed override exists), but the master toggle must be overridden.
		t.Fatalf("unexpected sniffer follow markers: %+v", svc.FollowSource)
	}
}

func TestPersistLocalOverridesGeoAutoUpdate(t *testing.T) {
	svc := config.DefaultServiceConfig()
	svc.FollowSource = []string{"geo-auto-update", "geo-update-interval"}
	autoUpdate := true
	interval := 12
	patch := &configSchema{GeoAutoUpdate: &autoUpdate, GeoUpdateInterval: &interval}
	persistLocalOverrides(svc, patch, &config.General{GeoAutoUpdate: autoUpdate, GeoUpdateInterval: interval})
	if svc.GeoAutoUpdate == nil || !*svc.GeoAutoUpdate || svc.GeoUpdateInterval == nil || *svc.GeoUpdateInterval != 12 {
		t.Fatalf("geo auto update overrides not persisted: %+v", svc)
	}
	if svc.IsFollowingSource("geo-auto-update") || svc.IsFollowingSource("geo-update-interval") {
		t.Fatalf("follow-source markers should be cleared: %+v", svc.FollowSource)
	}
}
