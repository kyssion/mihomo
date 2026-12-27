package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	C "github.com/metacubex/mihomo/constant"
)

func TestExtractAndSaveServiceConfig(t *testing.T) {
	home := t.TempDir()
	C.SetHomeDir(home)
	localPath := filepath.Join(home, "clash-config.yaml")
	raw, err := UnmarshalRawConfig([]byte(`external-controller: 127.0.0.1:19090
external-ui: ui
secret: abc
`))
	if err != nil {
		t.Fatal(err)
	}
	svc := ExtractServiceConfig(raw, home, localPath)
	if svc.ExternalController != "127.0.0.1:19090" || svc.ExternalUI != "ui" || svc.Secret != "abc" {
		t.Fatalf("unexpected extracted service config: %+v", svc)
	}
	if svc.ProxyEnabled {
		t.Fatal("proxy should be disabled by default in service config")
	}
	if svc.Mode == nil || svc.Mode.String() != "rule" || svc.LogLevel == nil || svc.LogLevel.String() != "info" ||
		svc.IPv6 == nil || !*svc.IPv6 || svc.SnifferEnabled == nil || *svc.SnifferEnabled ||
		svc.TCPConcurrent == nil || *svc.TCPConcurrent || svc.FindProcessMode == nil || svc.MixedPort == nil ||
		svc.Tun == nil || svc.TuicServer == nil {
		t.Fatalf("expected local client capabilities to be extracted: %+v", svc)
	}
	if len(svc.ConfigSources) != 1 || svc.ConfigSources[0].Name != "local" || svc.ConfigSources[0].Path != "clash-config.yaml" {
		t.Fatalf("unexpected config sources: %+v", svc.ConfigSources)
	}
	if err := svc.NormalizeAndValidate(home, localPath); err != nil {
		t.Fatalf("validate: %v", err)
	}

	svcPath := filepath.Join(home, "service.yaml")
	if err := SaveServiceConfig(svcPath, svc); err != nil {
		t.Fatalf("save: %v", err)
	}
	info, err := os.Stat(svcPath)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 permissions, got %o", info.Mode().Perm())
	}
	loaded, err := LoadServiceConfig(svcPath)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.ExternalController != svc.ExternalController || loaded.Secret != svc.Secret || loaded.ActiveConfigSource != "local" {
		t.Fatalf("loaded service config mismatch: %+v", loaded)
	}
	if loaded.Mode == nil || loaded.Mode.String() != "rule" || loaded.MixedPort == nil || loaded.Tun == nil ||
		loaded.SnifferEnabled == nil || loaded.ProxyEnabled {
		t.Fatalf("local capability fields not persisted: %+v", loaded)
	}
}

func TestServiceOverridesAndFollowSource(t *testing.T) {
	raw, err := UnmarshalRawConfig([]byte(`mode: rule
unified-delay: true
routing-mark: 7
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver:
    - 9.9.9.9
sniffer:
  enable: true
  sniff:
    TLS:
      ports: ["443"]
hosts:
  source.example: 1.2.3.4
`))
	if err != nil {
		t.Fatal(err)
	}
	svc := DefaultServiceConfig()
	svc.DNS = &RawDNS{Enable: true, EnhancedMode: C.DNSFakeIP, NameServer: []string{"1.1.1.1"}}
	svc.Sniffer = &RawSniffer{Enable: true, Sniffing: []string{"TLS"}}
	snifferEnabled := false
	svc.SnifferEnabled = &snifferEnabled
	unifiedDelay := false
	svc.UnifiedDelay = &unifiedDelay
	svc.Hosts = &map[string]any{"override.example": "5.6.7.8"}
	svc.ApplyToRaw(raw)
	if raw.DNS.NameServer[0] != "1.1.1.1" || raw.Sniffer.Enable || raw.UnifiedDelay {
		t.Fatalf("expected local DNS/sniffer/unified-delay overrides, got dns=%v sniffer=%v unified=%v", raw.DNS, raw.Sniffer, raw.UnifiedDelay)
	}
	if raw.Sniffer.Sniffing[0] != "TLS" || raw.RoutingMark != 7 {
		t.Fatalf("unexpected sniffer/routing values: %+v mark=%d", raw.Sniffer, raw.RoutingMark)
	}
	if _, ok := raw.Hosts["override.example"]; !ok {
		t.Fatalf("expected hosts override, got %+v", raw.Hosts)
	}

	if !svc.ResetOverride("dns") || !svc.IsFollowingSource("dns") {
		t.Fatal("expected ResetOverride(dns) to mark follow source")
	}
	if svc.ResetOverride("not-exist") {
		t.Fatal("ResetOverride should reject unknown keys")
	}
	if !svc.ResetOverride("sniffer") || svc.Sniffer != nil || svc.SnifferEnabled != nil ||
		!svc.IsFollowingSource("sniffer") || !svc.IsFollowingSource("sniffer-enabled") {
		t.Fatalf("expected ResetOverride(sniffer) to clear full sniffer override: %+v", svc)
	}
	raw2, err := UnmarshalRawConfig([]byte(`mode: rule
dns:
  enable: true
  nameserver:
    - 9.9.9.9
sniffer:
  enable: true
  sniff:
    HTTP:
      ports: ["80"]
unified-delay: true
routing-mark: 7
`))
	if err != nil {
		t.Fatal(err)
	}
	svc.ApplyToRaw(raw2)
	if raw2.DNS.NameServer[0] != "9.9.9.9" || !raw2.Sniffer.Enable || raw2.Sniffer.Sniffing != nil {
		t.Fatalf("follow-source dns/sniffer should use source values, got dns=%v sniffer=%v", raw2.DNS, raw2.Sniffer)
	}
	if raw2.UnifiedDelay {
		t.Fatal("unified-delay override should still apply")
	}
	if svc.PopulateLocalCapabilities(raw2, true); svc.DNS != nil || svc.Sniffer != nil {
		t.Fatal("PopulateLocalCapabilities should not refill reset DNS/sniffer")
	}
}

func TestNormalizeAndValidateSources(t *testing.T) {
	home := t.TempDir()
	C.SetHomeDir(home)
	localPath := filepath.Join(home, "clash-config.yaml")

	svc := DefaultServiceConfig()
	svc.ConfigSources = []ConfigSource{
		{Name: "local", Type: "local", Path: "clash-config.yaml"},
		{Name: "sub", Type: "remote", URL: "https://example.com/sub?token=abc"},
	}
	svc.ActiveConfigSource = "sub"
	if err := svc.NormalizeAndValidate(home, localPath); err != nil {
		t.Fatalf("validate valid sources: %v", err)
	}
	remote, ok := svc.FindSource("sub")
	if !ok {
		t.Fatal("missing remote source")
	}
	if remote.Timeout != 20 || remote.SizeLimit != 8*1024*1024 {
		t.Fatalf("expected defaults, got timeout=%d size=%d", remote.Timeout, remote.SizeLimit)
	}

	bad := DefaultServiceConfig()
	bad.ConfigSources = []ConfigSource{{Name: "bad", Type: "remote", URL: "ftp://example.com/x"}}
	bad.ActiveConfigSource = "bad"
	if err := bad.NormalizeAndValidate(home, localPath); err == nil || !strings.Contains(err.Error(), "invalid remote url") {
		t.Fatalf("expected invalid remote url error, got %v", err)
	}

	bad2 := DefaultServiceConfig()
	bad2.ConfigSources = []ConfigSource{{Name: "local", Type: "local", Path: "../outside.yaml"}}
	bad2.ActiveConfigSource = "local"
	if err := bad2.NormalizeAndValidate(home, localPath); err == nil {
		t.Fatal("expected unsafe local path to be rejected")
	}

	bad3 := DefaultServiceConfig()
	bad3.ExternalUI = "../outside"
	if err := bad3.NormalizeAndValidate(home, localPath); err == nil {
		t.Fatal("expected unsafe external-ui path to be rejected")
	}
	bad4 := DefaultServiceConfig()
	bad4.ExternalUIName = "../escape"
	if err := bad4.NormalizeAndValidate(home, localPath); err == nil {
		t.Fatal("expected unsafe external-ui-name to be rejected")
	}
}

func TestNormalizeAndValidateControlListenAddresses(t *testing.T) {
	home := t.TempDir()
	C.SetHomeDir(home)
	localPath := filepath.Join(home, "clash-config.yaml")
	valid := []string{"", "127.0.0.1:9090", "localhost:9090", ":9090", "[::1]:9090", "0.0.0.0:1", "example.com:65535"}
	for _, address := range valid {
		svc := DefaultServiceConfig()
		svc.ExternalController = address
		if err := svc.NormalizeAndValidate(home, localPath); err != nil {
			t.Fatalf("valid external-controller %q rejected: %v", address, err)
		}
		svc = DefaultServiceConfig()
		svc.ExternalControllerTLS = address
		if err := svc.NormalizeAndValidate(home, localPath); err != nil {
			t.Fatalf("valid external-controller-tls %q rejected: %v", address, err)
		}
	}
	invalid := []string{"127.0.0.1", "not-an-address", "127.0.0.1:abc", "127.0.0.1:0", "127.0.0.1:65536", "127.0.0.1:9090 extra"}
	for _, address := range invalid {
		svc := DefaultServiceConfig()
		svc.ExternalController = address
		if err := svc.NormalizeAndValidate(home, localPath); err == nil {
			t.Fatalf("invalid external-controller %q accepted", address)
		}
		svc = DefaultServiceConfig()
		svc.ExternalControllerTLS = address
		if err := svc.NormalizeAndValidate(home, localPath); err == nil {
			t.Fatalf("invalid external-controller-tls %q accepted", address)
		}
	}
}
