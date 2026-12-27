package configmanager

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
)

func findSourceStatus(statuses []SourceStatus, name string) *SourceStatus {
	for i := range statuses {
		if statuses[i].Name == name {
			return &statuses[i]
		}
	}
	return nil
}

func TestManagerCacheFallbackKeepsStatusAndCacheFlag(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)

	closedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	remoteURL := closedServer.URL + "/sub?token=fallback-secret"
	closedServer.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:     "remote",
		Type:     config.ConfigSourceRemote,
		URL:      remoteURL,
		Timeout:  1,
		Interval: 3600,
	}); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	cachedYAML := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 8.8.8.8", 1)
	meta := configsource.RemoteMeta{
		Name:       "remote",
		SourceType: configsource.CacheSourceRemote,
		URLHash:    configsource.URLHash(remoteURL),
		UpdatedAt:  time.Now().Add(-time.Minute),
		CheckedAt:  time.Now().Add(-time.Minute),
		Size:       len(cachedYAML),
		SHA256:     configsource.ContentSHA256([]byte(cachedYAML)),
	}
	if err := configsource.WriteRemoteCache(m.homeDir, "remote", []byte(cachedYAML), meta); err != nil {
		t.Fatalf("WriteRemoteCache: %v", err)
	}

	if err := m.ActivateSource(context.Background(), "remote"); err != nil {
		t.Fatalf("ActivateSource cache fallback: %v", err)
	}
	if m.Service().ActiveConfigSource != "remote" || m.CurrentSource() != "remote" {
		t.Fatalf("unexpected active/current source: %q / %q", m.Service().ActiveConfigSource, m.CurrentSource())
	}
	if raw := m.EffectiveRaw(); raw == nil || len(raw.DNS.NameServer) == 0 || raw.DNS.NameServer[0] != "8.8.8.8" {
		t.Fatalf("expected cached config applied, got %+v", raw)
	}
	status := findSourceStatus(m.SourcesStatus(), "remote")
	if status == nil || !status.FromCache || status.LastError == "" {
		t.Fatalf("cache fallback status should keep fromCache and lastError, got %+v", status)
	}
	if strings.Contains(status.LastError, "fallback-secret") {
		t.Fatalf("source error leaked URL token: %q", status.LastError)
	}

	// Reloading the active source while remote fetch fails must keep the same
	// cache/error diagnostics instead of clearing them after a successful apply.
	if err := m.ApplyActive(context.Background()); err != nil {
		t.Fatalf("ApplyActive cache fallback: %v", err)
	}
	status = findSourceStatus(m.SourcesStatus(), "remote")
	if status == nil || !status.FromCache || status.LastError == "" {
		t.Fatalf("ApplyActive cache fallback lost status: %+v", status)
	}

	// A fresh fetch should clear the fallback error and cache flag.
	freshYAML := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 1.1.1.1", 1)
	freshServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(freshYAML))
	}))
	defer freshServer.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:     "remote",
		Type:     config.ConfigSourceRemote,
		URL:      freshServer.URL + "/sub?token=fresh-secret",
		Timeout:  5,
		Interval: 3600,
	}); err != nil {
		t.Fatalf("UpdateSource fresh: %v", err)
	}
	if err := m.ApplyActive(context.Background()); err != nil {
		t.Fatalf("ApplyActive fresh: %v", err)
	}
	status = findSourceStatus(m.SourcesStatus(), "remote")
	if status == nil || status.FromCache || status.LastError != "" || status.LastSuccessAt == nil {
		t.Fatalf("fresh fetch should clear cache/error status: %+v", status)
	}
	if raw := m.EffectiveRaw(); raw == nil || raw.DNS.NameServer[0] != "1.1.1.1" {
		t.Fatalf("expected fresh config applied, got %+v", raw)
	}
}

func TestManagerActivateRemoteFailureWithoutCacheRecordsError(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	closedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	remoteURL := closedServer.URL
	closedServer.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:    "offline",
		Type:    config.ConfigSourceRemote,
		URL:     remoteURL,
		Timeout: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.ActivateSource(context.Background(), "offline"); err == nil {
		t.Fatal("expected activation without cache to fail")
	}
	if m.Service().ActiveConfigSource != "local" || m.CurrentSource() != "local" {
		t.Fatalf("failed activation changed active source: %q / %q", m.Service().ActiveConfigSource, m.CurrentSource())
	}
	status := findSourceStatus(m.SourcesStatus(), "offline")
	if status == nil || status.LastError == "" || status.FromCache {
		t.Fatalf("expected recorded fetch error without cache flag, got %+v", status)
	}
}

func TestManagerDiffRemotePrefersFreshFetchWithCacheFallback(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	freshYAML := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 1.1.1.1", 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(freshYAML))
	}))
	defer server.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:    "remote-diff",
		Type:    config.ConfigSourceRemote,
		URL:     server.URL + "/sub?token=diff-secret",
		Timeout: 5,
	}); err != nil {
		t.Fatal(err)
	}
	cachedYAML := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 4.4.4.4", 1)
	if err := configsource.WriteRemoteCache(m.homeDir, "remote-diff", []byte(cachedYAML), configsource.RemoteMeta{
		Name:       "remote-diff",
		SourceType: configsource.CacheSourceRemote,
		URLHash:    configsource.URLHash(server.URL + "/sub?token=diff-secret"),
		UpdatedAt:  time.Now().Add(-time.Hour),
		CheckedAt:  time.Now().Add(-time.Hour),
		Size:       len(cachedYAML),
		SHA256:     configsource.ContentSHA256([]byte(cachedYAML)),
	}); err != nil {
		t.Fatal(err)
	}

	diff, err := m.DiffConfig(context.Background(), DiffRequest{Source: "remote-diff"})
	if err != nil {
		t.Fatalf("DiffConfig fresh: %v", err)
	}
	if diff.Candidate == nil || diff.Candidate.FromCache {
		t.Fatalf("diff should use fresh remote content, got %+v", diff.Candidate)
	}
	found := false
	for _, field := range diff.DNS.Fields {
		if field.Field == "nameserver" {
			found = true
			if got := canonicalJSON(field.To); !strings.Contains(got, `"1.1.1.1"`) {
				t.Fatalf("unexpected fresh nameserver diff: %s", got)
			}
		}
	}
	if !diff.DNS.Changed || !found {
		t.Fatalf("expected DNS diff from fresh remote config, got %+v", diff.DNS)
	}

	// Stop the origin server: diff falls back to the cached snapshot and flags it.
	server.Close()
	diff, err = m.DiffConfig(context.Background(), DiffRequest{Source: "remote-diff"})
	if err != nil {
		t.Fatalf("DiffConfig cache fallback: %v", err)
	}
	if diff.Candidate == nil || !diff.Candidate.FromCache {
		t.Fatalf("expected cache fallback candidate, got %+v", diff.Candidate)
	}
	found = false
	for _, field := range diff.DNS.Fields {
		if field.Field == "nameserver" {
			found = true
			if got := canonicalJSON(field.To); !strings.Contains(got, `"4.4.4.4"`) {
				t.Fatalf("unexpected cached nameserver diff: %s", got)
			}
		}
	}
	if !found {
		t.Fatalf("expected cached nameserver diff, got %+v", diff.DNS)
	}
}

func TestManagerRefreshInactiveLocalDoesNotChangeCurrentSource(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	otherYAML := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 9.9.9.9", 1)
	if err := os.WriteFile(filepath.Join(m.homeDir, "other.yaml"), []byte(otherYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateSource(config.ConfigSource{Name: "other", Type: config.ConfigSourceLocal, Path: "other.yaml"}); err != nil {
		t.Fatal(err)
	}
	if m.CurrentSource() != "local" {
		t.Fatalf("expected local current source, got %q", m.CurrentSource())
	}
	if err := m.RefreshSource(context.Background(), "other"); err != nil {
		t.Fatalf("RefreshSource inactive local: %v", err)
	}
	if m.CurrentSource() != "local" {
		t.Fatalf("refreshing inactive local source changed current source to %q", m.CurrentSource())
	}
	if m.Service().ActiveConfigSource != "local" {
		t.Fatalf("active source changed to %q", m.Service().ActiveConfigSource)
	}
	status := findSourceStatus(m.SourcesStatus(), "other")
	if status == nil || status.LastSuccessAt == nil {
		t.Fatalf("expected inactive source status updated, got %+v", status)
	}
}

func TestManagerRenameMissingSameNameRejected(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	if err := m.RenameSource("missing", "missing"); err == nil {
		t.Fatal("expected renaming nonexistent source to fail")
	}
}

func TestManagerBackupIncludesCustomLocalSource(t *testing.T) {
	m, defaultPath := setupPhase3Manager(t, phase3LocalYAML)
	customPath := filepath.Join(m.homeDir, "custom.yaml")
	customYAML := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 1.1.1.1", 1)
	if err := os.WriteFile(customPath, []byte(customYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateSource(config.ConfigSource{Name: "custom", Type: config.ConfigSourceLocal, Path: "custom.yaml"}); err != nil {
		t.Fatal(err)
	}
	if err := m.ActivateSource(context.Background(), "custom"); err != nil {
		t.Fatalf("ActivateSource custom: %v", err)
	}
	created, err := m.CreateLocalBackups("manual")
	if err != nil {
		t.Fatalf("CreateLocalBackups: %v", err)
	}
	foundCustom := false
	for _, meta := range created {
		switch meta.Kind {
		case BackupKindClashConfig:
			if meta.Filename != filepath.Base(defaultPath) {
				t.Fatalf("unexpected clash backup: %+v", meta)
			}
		case BackupKindConfigSource:
			if meta.Source == "custom" && meta.Filename == "custom.yaml" {
				foundCustom = true
			}
		}
	}
	if !foundCustom {
		t.Fatalf("expected custom local source backup, got %+v", created)
	}
	// The default local source pointing at defaultPath is not duplicated as a config-source backup.
	countSourceBackups := 0
	for _, meta := range created {
		if meta.Kind == BackupKindConfigSource {
			countSourceBackups++
		}
	}
	if countSourceBackups != 1 {
		t.Fatalf("expected one config-source backup, got %d (%+v)", countSourceBackups, created)
	}
}

func TestManagerChangedRemoteURLDoesNotFallbackToOldCache(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	oldServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(phase3LocalYAML))
	}))
	defer oldServer.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:    "remote-url",
		Type:    config.ConfigSourceRemote,
		URL:     oldServer.URL + "/old?token=old",
		Timeout: 2,
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshSource(context.Background(), "remote-url"); err != nil {
		t.Fatalf("RefreshSource old URL: %v", err)
	}
	// Confirm the cache exists for the old URL.
	if _, meta, err := configsource.ReadRemoteCache(m.homeDir, "remote-url"); err != nil || meta.URLHash == "" {
		t.Fatalf("expected old cache metadata with URLHash, meta=%+v err=%v", meta, err)
	}

	closedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	newURL := closedServer.URL + "/new?token=new"
	closedServer.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:    "remote-url",
		Type:    config.ConfigSourceRemote,
		URL:     newURL,
		Timeout: 1,
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.ActivateSource(context.Background(), "remote-url"); err == nil {
		t.Fatal("expected activation with changed URL and failed fetch to fail instead of using old cache")
	}
	if m.Service().ActiveConfigSource != "local" || m.CurrentSource() != "local" {
		t.Fatalf("failed activation changed active source: %q / %q", m.Service().ActiveConfigSource, m.CurrentSource())
	}
	if _, err := m.ReadSourceContent("remote-url"); err == nil {
		t.Fatal("expected remote content preview to reject cache belonging to old URL")
	}
}

func TestDisabledDNSOverrideDoesNotRequireDefaultNameserver(t *testing.T) {
	home := t.TempDir()
	localPath := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(localPath, []byte("mixed-port: 0\nrules:\n  - MATCH,DIRECT\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	svc := config.DefaultServiceConfig()
	svc.DNS = &config.RawDNS{Enable: false}
	if _, err := config.ParseWithService([]byte("mixed-port: 0\nrules:\n  - MATCH,DIRECT\n"), svc); err != nil {
		t.Fatalf("disabled DNS override should parse without default-nameserver: %v", err)
	}
}

func TestIsSafeBackupIDRejectsWindowsReservedNames(t *testing.T) {
	for _, id := range []string{"CON", "nul", "COM1", "AUX.json"} {
		if isSafeBackupID(id) {
			t.Fatalf("expected reserved id %q to be rejected", id)
		}
	}
	for _, id := range []string{"20260101-000000-abc", "backup-1"} {
		if !isSafeBackupID(id) {
			t.Fatalf("expected regular id %q to be accepted", id)
		}
	}
}

func TestResolveActiveDoesNotCacheInvalidRemoteConfig(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	t.Cleanup(func() { C.SetHomeDir(oldHome) })
	localPath := filepath.Join(home, "clash-config.yaml")
	validLocal := []byte("mixed-port: 0\nmode: rule\nrules:\n  - MATCH,DIRECT\n")
	if err := os.WriteFile(localPath, validLocal, 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("mixed-port: not-a-number\n"))
	}))
	defer server.Close()
	m, err := New(Options{HomeDir: home, ServicePath: filepath.Join(home, "service.yaml"), DefaultLocalPath: localPath})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	if err := m.UpdateServiceOverrides(func(svc *config.ServiceConfig) {
		svc.ConfigSources = append(svc.ConfigSources, config.ConfigSource{Name: "bad-remote", Type: config.ConfigSourceRemote, URL: server.URL, Timeout: 5})
		svc.ActiveConfigSource = "bad-remote"
	}); err != nil {
		t.Fatal(err)
	}
	data, err := m.ResolveActive()
	if err != nil {
		t.Fatalf("expected fallback to local config, got %v", err)
	}
	if string(data) != string(validLocal) {
		t.Fatalf("unexpected fallback data: %q", data)
	}
	if _, _, err := configsource.ReadRemoteCache(home, "bad-remote"); err == nil {
		t.Fatal("invalid remote config must not be written to the cache")
	}
}
