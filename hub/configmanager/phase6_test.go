package configmanager

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	LC "github.com/metacubex/mihomo/listener/config"
	RW "github.com/metacubex/mihomo/rules/wrapper"
)

func TestBuildConfigDiffCoversAdditionalSections(t *testing.T) {
	from := config.DefaultRawConfig()
	same := buildConfigDiff(from, config.DefaultRawConfig())
	if same.Changed {
		t.Fatalf("equal default configs should not produce a diff: %+v", same)
	}

	to := config.DefaultRawConfig()
	to.UnifiedDelay = true
	to.Sniffer.Enable = true
	to.IPTables.Enable = true
	to.NTP.Enable = true
	to.GeoXUrl.GeoIp = "https://example.com/geoip.dat"
	to.Experimental.QUICGoDisableGSO = true
	to.Profile.StoreFakeIP = true
	to.TuicServer.Enable = true
	to.TLS.Certificate = "cert-data"
	to.Hosts = map[string]any{"example.com": "1.2.3.4"}
	to.Listeners = []map[string]any{{"name": "extra", "type": "mixed", "port": 7891}}
	to.Tunnels = []LC.Tunnel{{Network: []string{"tcp"}, Address: "127.0.0.1:6666", Target: "example.com:443"}}
	to.SubRules = map[string][]string{"group1": {"DOMAIN,sub.example.com,DIRECT"}}
	to.Tun.ExcludeSrcPort = []uint16{53}
	to.DNS.IPv6Timeout = 200
	to.ExternalController = "127.0.0.1:9090"
	to.Secret = "top-secret"
	to.ShadowSocksConfig = "aes-256-gcm:super-password"
	to.VmessConfig = "vmess-token"
	to.ClashForAndroid.AppendSystemDNS = true

	diff := buildConfigDiff(from, to)
	if !diff.Changed {
		t.Fatal("expected changed diff")
	}
	checks := map[string]bool{
		"general":      diff.General.Changed,
		"sniffer":      diff.Sniffer.Changed,
		"iptables":     diff.IPTables.Changed,
		"ntp":          diff.NTP.Changed,
		"geoxUrl":      diff.GeoXUrl.Changed,
		"experimental": diff.Experimental.Changed,
		"profile":      diff.Profile.Changed,
		"tuicServer":   diff.TuicServer.Changed,
		"tls":          diff.TLS.Changed,
		"hosts":        diff.Hosts.hasChanges(),
		"listeners":    diff.Listeners.hasChanges(),
		"tunnels":      diff.Tunnels.hasChanges(),
		"subRules":     diff.SubRules.hasChanges(),
		"tun":          diff.Tun.Changed,
		"dns":          diff.DNS.Changed,
	}
	for name, changed := range checks {
		if !changed {
			t.Errorf("expected %s section to be marked changed", name)
		}
	}
	if len(diff.Tun.Fields) == 0 || diff.Tun.Fields[0].Field == "" {
		t.Fatalf("expected tun field diff: %+v", diff.Tun)
	}
	for _, field := range diff.TLS.Fields {
		if field.Field == "certificate" && (field.From == "cert-data" || field.To == "cert-data") {
			t.Fatalf("TLS certificate value should be redacted in diff: %+v", field)
		}
	}
	sensitive := map[string]bool{
		"secret":              false,
		"ss-config":           false,
		"vmess-config":        false,
		"external-controller": false,
		"clash-for-android":   false,
	}
	for _, field := range diff.General.Fields {
		if _, ok := sensitive[field.Field]; !ok {
			continue
		}
		sensitive[field.Field] = true
		if field.Field == "secret" || field.Field == "ss-config" || field.Field == "vmess-config" {
			if field.To != "***" {
				t.Errorf("general field %s should be redacted, got %#v", field.Field, field.To)
			}
		}
	}
	for field, found := range sensitive {
		if !found {
			t.Errorf("expected general diff to include changed field %s", field)
		}
	}
}

func TestManagerExplicitModeRejectsSourceRefreshAndActivate(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	t.Cleanup(func() { C.SetHomeDir(oldHome) })

	explicitBytes := []byte("mixed-port: 0\nmode: rule\nlog-level: silent\n")
	m, err := New(Options{
		HomeDir:          home,
		DefaultLocalPath: filepath.Join(home, "clash-config.yaml"),
		Explicit:         true,
		ExplicitBytes:    explicitBytes,
	})
	if err != nil {
		t.Fatalf("New explicit: %v", err)
	}
	t.Cleanup(m.Stop)
	if _, err := m.ResolveActive(); err != nil {
		t.Fatalf("ResolveActive: %v", err)
	}
	m.SetApplier(func(clashBytes []byte, svc *config.ServiceConfig) error {
		_, err := config.ParseWithService(clashBytes, svc)
		return err
	})
	if err := m.RefreshSource(context.Background(), "local"); !errors.Is(err, ErrExplicitMode) {
		t.Fatalf("expected ErrExplicitMode from RefreshSource, got %v", err)
	}
	if err := m.ActivateSource(context.Background(), "local"); !errors.Is(err, ErrExplicitMode) {
		t.Fatalf("expected ErrExplicitMode from ActivateSource, got %v", err)
	}
	if got := m.CurrentSource(); got != "local" {
		t.Fatalf("explicit mode current source changed to %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, ServiceFileName)); !os.IsNotExist(err) {
		t.Fatalf("explicit mode should not create service.yaml: %v", err)
	}
}

func TestParseWithServiceDisabledSubRules(t *testing.T) {
	const rawYAML = `mixed-port: 0
mode: rule
log-level: silent
proxies:
  - name: p
    type: http
    server: 127.0.0.1
    port: 8080
sub-rules:
  group1:
    - DOMAIN,sub.example.com,p
rules:
  - SUB-RULE,(NETWORK,TCP),group1
  - MATCH,DIRECT
`
	svc := config.DefaultServiceConfig()
	cfg, err := config.ParseWithService([]byte(rawYAML), svc)
	if err != nil {
		t.Fatalf("initial parse: %v", err)
	}
	subRule := cfg.SubRules["group1"][0]
	if _, ok := subRule.(C.RuleWrapper); !ok {
		t.Fatal("sub-rule should be wrapped with RuleWrapper")
	}
	key := RW.RuleKey(subRule)
	if key == "" {
		t.Fatal("expected non-empty sub-rule key")
	}
	svc.DisabledRules = []string{key}
	cfg2, err := config.ParseWithService([]byte(rawYAML), svc)
	if err != nil {
		t.Fatalf("parse with disabled sub-rule: %v", err)
	}
	if !cfg2.SubRules["group1"][0].(C.RuleWrapper).IsDisabled() {
		t.Fatal("persisted disabled sub-rule was not applied")
	}
}
