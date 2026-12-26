package route

import (
	"testing"

	"github.com/metacubex/mihomo/config"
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
}
