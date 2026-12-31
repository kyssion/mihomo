package configmanager

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
)

const localYAML = `mixed-port: 0
mode: rule
external-controller: 127.0.0.1:19090
secret: local-secret
`

func TestManagerLocalAndRemoteSources(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	defer C.SetHomeDir(oldHome)

	localPath := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(localPath, []byte(localYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	m, err := New(Options{
		HomeDir:          home,
		DefaultLocalPath: localPath,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer m.Stop()
	C.SetHomeDir(home)

	servicePath := filepath.Join(home, "service.yaml")
	if _, err := os.Stat(servicePath); err != nil {
		t.Fatalf("expected service.yaml to be created: %v", err)
	}
	svc := m.Service()
	if svc.ExternalController != "127.0.0.1:19090" || svc.Secret != "local-secret" || svc.ActiveConfigSource != "local" {
		t.Fatalf("unexpected extracted service config: %+v", svc)
	}
	if svc.ProxyEnabled {
		t.Fatal("expected proxy to be disabled by default")
	}
	if svc.Mode == nil || svc.Mode.String() != "rule" || svc.MixedPort == nil || *svc.MixedPort != 0 {
		t.Fatalf("expected local capabilities to be extracted into service config: %+v", svc)
	}
	data, err := m.ResolveActive()
	if err != nil || string(data) != localYAML {
		t.Fatalf("ResolveActive local: %v %q", err, data)
	}
	if m.CurrentSource() != "local" {
		t.Fatalf("expected current source local, got %q", m.CurrentSource())
	}

	var mu sync.Mutex
	var applied []byte
	m.SetApplier(func(clashBytes []byte, svc *config.ServiceConfig) error {
		mu.Lock()
		applied = append([]byte(nil), clashBytes...)
		mu.Unlock()
		return nil
	})

	remoteBody := "mixed-port: 0\nmode: global\nexternal-controller: 127.0.0.1:19999\nsecret: evil\n"
	var remoteContentMu sync.Mutex
	remoteContent := remoteBody
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		remoteContentMu.Lock()
		defer remoteContentMu.Unlock()
		_, _ = w.Write([]byte(remoteContent))
	}))
	defer server.Close()
	remoteURL := server.URL + "/sub?token=super-secret-token"

	if err := m.UpdateSource(config.ConfigSource{
		Name: "remote-test",
		Type: config.ConfigSourceRemote,
		URL:  remoteURL,
	}); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	if err := m.ActivateSource(context.Background(), "remote-test"); err != nil {
		t.Fatalf("ActivateSource remote: %v", err)
	}
	mu.Lock()
	gotApplied := string(applied)
	mu.Unlock()
	if gotApplied != remoteBody {
		t.Fatalf("expected remote config applied, got %q", gotApplied)
	}
	if m.CurrentSource() != "remote-test" {
		t.Fatalf("expected current remote-test, got %q", m.CurrentSource())
	}
	if _, err := os.Stat(filepath.Join(home, "config-sources")); err != nil {
		t.Fatalf("expected config source cache dir: %v", err)
	}
	loaded, err := config.LoadServiceConfig(servicePath)
	if err != nil {
		t.Fatalf("reload service config: %v", err)
	}
	if loaded.ActiveConfigSource != "remote-test" || loaded.ExternalController != "127.0.0.1:19090" || loaded.Secret != "local-secret" {
		t.Fatalf("service config changed unexpectedly: %+v", loaded)
	}

	// refresh applies updated remote content
	remoteContentMu.Lock()
	remoteContent = "mixed-port: 0\nmode: direct\n"
	remoteContentMu.Unlock()
	if err := m.RefreshSource(context.Background(), "remote-test"); err != nil {
		t.Fatalf("RefreshSource: %v", err)
	}
	mu.Lock()
	gotApplied = string(applied)
	mu.Unlock()
	if gotApplied != "mixed-port: 0\nmode: direct\n" {
		t.Fatalf("expected refreshed remote config, got %q", gotApplied)
	}

	// fetch failure: manual refresh errors without masking token, status records error
	server.Close()
	err = m.RefreshSource(context.Background(), "remote-test")
	if err == nil {
		t.Fatal("expected refresh error after server closed")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("error leaked URL token: %v", err)
	}
	statuses := m.SourcesStatus()
	var remoteStatus *SourceStatus
	for i := range statuses {
		if statuses[i].Name == "remote-test" {
			remoteStatus = &statuses[i]
		}
	}
	if remoteStatus == nil || remoteStatus.LastError == "" || strings.Contains(remoteStatus.LastError, "super-secret-token") {
		t.Fatalf("unexpected remote status after failure: %+v", remoteStatus)
	}

	// startup resolution with server down falls back to cached snapshot
	cached, err := m.ResolveActive()
	if err != nil {
		t.Fatalf("ResolveActive fallback: %v", err)
	}
	if string(cached) != "mixed-port: 0\nmode: direct\n" {
		t.Fatalf("expected cached remote snapshot, got %q", cached)
	}

	// switch back to local, then delete inactive remote source
	if err := m.ActivateSource(context.Background(), "local"); err != nil {
		t.Fatalf("ActivateSource local: %v", err)
	}
	mu.Lock()
	gotApplied = string(applied)
	mu.Unlock()
	if gotApplied != localYAML || m.CurrentSource() != "local" {
		t.Fatalf("expected local applied after switching back, got %q / %q", gotApplied, m.CurrentSource())
	}
	if err := m.DeleteSource("remote-test"); err != nil {
		t.Fatalf("DeleteSource: %v", err)
	}
	if _, ok := m.Service().FindSource("remote-test"); ok {
		t.Fatal("expected remote source to be deleted")
	}
}

func TestManagerExplicitModeAndError(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	defer C.SetHomeDir(oldHome)

	explicitBytes := []byte("mode: direct\nsecret: cli-secret\n")
	m, err := New(Options{
		HomeDir:          home,
		DefaultLocalPath: filepath.Join(home, "clash-config.yaml"),
		Explicit:         true,
		ExplicitBytes:    explicitBytes,
	})
	if err != nil {
		t.Fatalf("New explicit: %v", err)
	}
	defer m.Stop()
	data, err := m.ResolveActive()
	if err != nil || string(data) != string(explicitBytes) {
		t.Fatalf("expected explicit bytes, got %q err=%v", data, err)
	}
	if _, err := os.Stat(filepath.Join(home, "service.yaml")); !os.IsNotExist(err) {
		t.Fatalf("explicit mode should not create service.yaml, got %v", err)
	}

	var mu sync.Mutex
	var applied []byte
	m.SetApplier(func(clashBytes []byte, svc *config.ServiceConfig) error {
		mu.Lock()
		applied = append([]byte(nil), clashBytes...)
		mu.Unlock()
		return nil
	})
	if err := m.ApplyActive(context.Background()); err != nil {
		t.Fatalf("ApplyActive explicit: %v", err)
	}
	mu.Lock()
	got := string(applied)
	mu.Unlock()
	if got != string(explicitBytes) {
		t.Fatalf("expected explicit bytes after ApplyActive, got %q", got)
	}
}

func TestManagerMigratesExistingServiceConfig(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	defer C.SetHomeDir(oldHome)

	localPath := filepath.Join(home, "clash-config.yaml")
	localYAML := "mixed-port: 17890\nmode: direct\nlog-level: debug\nsniffer:\n  enable: true\nexternal-controller: 127.0.0.1:19090\nsecret: old-secret\n"
	if err := os.WriteFile(localPath, []byte(localYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	servicePath := filepath.Join(home, "service.yaml")
	oldService := `external-controller: 127.0.0.1:19090
secret: old-secret
config-sources:
  - name: local
    type: local
    path: clash-config.yaml
active-config-source: local
`
	if err := os.WriteFile(servicePath, []byte(oldService), 0o600); err != nil {
		t.Fatal(err)
	}

	m, err := New(Options{HomeDir: home, DefaultLocalPath: localPath})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer m.Stop()
	svc := m.Service()
	if svc.Mode == nil || svc.Mode.String() != "direct" || svc.MixedPort == nil || *svc.MixedPort != 17890 ||
		svc.LogLevel == nil || svc.LogLevel.String() != "debug" || svc.SnifferEnabled == nil || !*svc.SnifferEnabled {
		t.Fatalf("existing service config was not migrated from local config: %+v", svc)
	}
	if svc.ProxyEnabled {
		t.Fatal("expected migrated proxy-enabled default false")
	}
	saved, err := config.LoadServiceConfig(servicePath)
	if err != nil {
		t.Fatalf("reload migrated service config: %v", err)
	}
	if saved.MixedPort == nil || *saved.MixedPort != 17890 || saved.Mode == nil || saved.Mode.String() != "direct" {
		t.Fatalf("migrated service config was not persisted: %+v", saved)
	}
}

func TestManagerUpdateServiceOverrides(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	defer C.SetHomeDir(oldHome)

	localPath := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(localPath, []byte(localYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{HomeDir: home, DefaultLocalPath: localPath})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer m.Stop()

	if err := m.UpdateServiceOverrides(func(svc *config.ServiceConfig) {
		port := 17891
		svc.MixedPort = &port
		allowLan := true
		svc.AllowLan = &allowLan
		snifferEnabled := true
		svc.SnifferEnabled = &snifferEnabled
		svc.Tun = &config.RawTun{Enable: false, Stack: C.TunMixed}
		svc.ProxyEnabled = true
	}); err != nil {
		t.Fatalf("UpdateServiceOverrides: %v", err)
	}
	saved, err := config.LoadServiceConfig(filepath.Join(home, "service.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.MixedPort == nil || *saved.MixedPort != 17891 || saved.AllowLan == nil || !*saved.AllowLan ||
		saved.SnifferEnabled == nil || !*saved.SnifferEnabled || saved.Tun == nil || saved.Tun.Stack != C.TunMixed ||
		!saved.ProxyEnabled {
		t.Fatalf("service overrides not persisted: %+v", saved)
	}
	if got := m.Service(); got.MixedPort == nil || *got.MixedPort != 17891 {
		t.Fatalf("in-memory service overrides not updated: %+v", got)
	}
}

func TestManagerUpdateServiceConfigAndApply(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	defer C.SetHomeDir(oldHome)

	localPath := filepath.Join(home, "clash-config.yaml")
	localContent := `mixed-port: 0
mode: rule
dns:
  enable: true
  enhanced-mode: fake-ip
  nameserver:
    - 223.5.5.5
external-controller: 127.0.0.1:19090
secret: local-secret
`
	if err := os.WriteFile(localPath, []byte(localContent), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{HomeDir: home, DefaultLocalPath: localPath})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer m.Stop()

	appliedCount := 0
	m.SetApplier(func(clashBytes []byte, svc *config.ServiceConfig) error {
		if _, err := config.ParseWithService(clashBytes, svc); err != nil {
			return err
		}
		appliedCount++
		return nil
	})
	if _, err := m.ResolveActive(); err != nil {
		t.Fatalf("ResolveActive: %v", err)
	}

	candidate, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	candidate.DNS = &config.RawDNS{
		Enable:            true,
		EnhancedMode:      C.DNSMapping,
		NameServer:        []string{"1.1.1.1"},
		DefaultNameserver: []string{"223.5.5.5"},
	}
	if err := m.UpdateServiceConfigAndApply(context.Background(), candidate, true); err != nil {
		t.Fatalf("UpdateServiceConfigAndApply: %v", err)
	}
	if appliedCount != 1 {
		t.Fatalf("expected active config to be applied once, got %d", appliedCount)
	}
	if raw := m.EffectiveRaw(); raw == nil || raw.DNS.NameServer[0] != "1.1.1.1" {
		t.Fatalf("expected effective raw DNS override, got %+v", raw)
	}
	saved, err := config.LoadServiceConfig(filepath.Join(home, "service.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.DNS == nil || saved.DNS.NameServer[0] != "1.1.1.1" {
		t.Fatalf("expected DNS override persisted, got %+v", saved.DNS)
	}

	// invalid candidate must not overwrite the persisted service config
	invalid, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	invalid.DNS = &config.RawDNS{Enable: true, DefaultNameserver: []string{"223.5.5.5"}}
	if err := m.UpdateServiceConfigAndApply(context.Background(), invalid, true); err == nil {
		t.Fatal("expected invalid DNS config to be rejected")
	}
	if appliedCount != 1 {
		t.Fatalf("invalid config should not be applied, applied=%d", appliedCount)
	}
	afterInvalid, err := config.LoadServiceConfig(filepath.Join(home, "service.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if afterInvalid.DNS == nil || afterInvalid.DNS.NameServer[0] != "1.1.1.1" {
		t.Fatalf("invalid update should not change service.yaml: %+v", afterInvalid.DNS)
	}

	// resetting DNS to follow source applies the local source DNS again
	reset, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	if !reset.ResetOverride("dns") {
		t.Fatal("expected ResetOverride(dns) to succeed")
	}
	if err := m.UpdateServiceConfigAndApply(context.Background(), reset, true); err != nil {
		t.Fatalf("reset DNS apply: %v", err)
	}
	if raw := m.EffectiveRaw(); raw == nil || raw.DNS.NameServer[0] != "223.5.5.5" {
		t.Fatalf("expected source DNS after reset, got %+v", raw)
	}
	saved, err = config.LoadServiceConfig(filepath.Join(home, "service.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if saved.DNS != nil || !saved.IsFollowingSource("dns") {
		t.Fatalf("expected DNS reset persisted as follow-source, got dns=%+v follow=%v", saved.DNS, saved.FollowSource)
	}
}

func TestManagerExplicitPathOutsideHome(t *testing.T) {
	oldHome := C.Path.HomeDir()
	base := t.TempDir()
	home := filepath.Join(base, "mihomo_config")
	outside := filepath.Join(base, "outside")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	C.SetHomeDir(home)
	defer C.SetHomeDir(oldHome)

	explicitPath := filepath.Join(outside, "custom.yaml")
	explicitContent := []byte("mixed-port: 0\nmode: direct\nexternal-controller: 127.0.0.1:19091\n")
	if err := os.WriteFile(explicitPath, explicitContent, 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{
		HomeDir:          home,
		DefaultLocalPath: filepath.Join(home, C.DefaultConfigFileName),
		Explicit:         true,
		ExplicitPath:     explicitPath,
	})
	if err != nil {
		t.Fatalf("New explicit path outside home: %v", err)
	}
	defer m.Stop()
	data, err := m.ResolveActive()
	if err != nil || string(data) != string(explicitContent) {
		t.Fatalf("expected explicit file content, got %q err=%v", data, err)
	}
	if m.Service().ExternalController != "127.0.0.1:19091" {
		t.Fatalf("unexpected extracted controller: %q", m.Service().ExternalController)
	}
	if _, err := os.Stat(filepath.Join(home, "service.yaml")); !os.IsNotExist(err) {
		t.Fatalf("explicit mode should not create service.yaml, got %v", err)
	}
}

func TestReloadApplyFailurePreservesSource(t *testing.T) {
	home := t.TempDir()
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(home)
	path := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(path, []byte(localYAML), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{HomeDir: home, DefaultLocalPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if _, err = m.ResolveActive(); err != nil {
		t.Fatal(err)
	}
	old := m.Service()
	next, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	next.Secret = "changed"
	if err = config.SaveServiceConfig(m.servicePath, next); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("mode: direct\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, err = m.ReloadAndApply(func(data []byte, svc *config.ServiceConfig) error {
		if svc.Secret != "changed" || string(data) != "mode: direct\n" {
			t.Fatal("wrong candidate")
		}
		return os.ErrPermission
	})
	if err != os.ErrPermission || m.Service() != old || string(m.lastBytes) != localYAML {
		t.Fatalf("failed reload replaced running configuration: %v", err)
	}
}
