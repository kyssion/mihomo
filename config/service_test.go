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
