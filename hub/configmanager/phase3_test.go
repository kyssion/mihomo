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
	"github.com/metacubex/mihomo/tunnel"
)

const phase3LocalYAML = `mixed-port: 17910
mode: rule
log-level: silent
external-controller: 127.0.0.1:19090
secret: local-secret
dns:
  enable: true
  enhanced-mode: redir-host
  nameserver:
    - 223.5.5.5
proxies:
  - name: a
    type: http
    server: 127.0.0.1
    port: 8080
  - name: b
    type: http
    server: 127.0.0.1
    port: 8081
proxy-groups:
  - name: g
    type: select
    proxies: [a, b, DIRECT]
rules:
  - DOMAIN,example.com,a
  - MATCH,DIRECT
`

func setupPhase3Manager(t *testing.T, localYAML string) (*Manager, string) {
	t.Helper()
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	t.Cleanup(func() { C.SetHomeDir(oldHome) })
	localPath := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(localPath, []byte(localYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{HomeDir: home, DefaultLocalPath: localPath})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(m.Stop)
	m.SetApplier(func(clashBytes []byte, svc *config.ServiceConfig) error {
		_, err := config.ParseWithService(clashBytes, svc)
		return err
	})
	if _, err := m.ResolveActive(); err != nil {
		t.Fatalf("ResolveActive: %v", err)
	}
	return m, localPath
}

func TestManagerSourceContentReadWrite(t *testing.T) {
	m, localPath := setupPhase3Manager(t, phase3LocalYAML)

	info, err := m.ReadSourceContent("local")
	if err != nil {
		t.Fatalf("ReadSourceContent: %v", err)
	}
	if info.ReadOnly || info.Content != phase3LocalYAML || info.Size != len(phase3LocalYAML) || info.SHA256 == "" {
		t.Fatalf("unexpected local content info: %+v", info)
	}

	// invalid YAML must be rejected without changing the file or creating backups
	badContent := "mixed-port: not-a-number\n"
	if _, _, err := m.WriteSourceContent(context.Background(), "local", badContent, true); err == nil {
		t.Fatal("expected invalid YAML to be rejected")
	}
	current, _ := os.ReadFile(localPath)
	if string(current) != phase3LocalYAML {
		t.Fatal("invalid write modified local config file")
	}
	backups, err := m.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 0 {
		t.Fatalf("invalid write should not create backups, got %+v", backups)
	}

	updated := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 1.1.1.1", 1)
	written, applied, err := m.WriteSourceContent(context.Background(), "local", updated, true)
	if err != nil {
		t.Fatalf("WriteSourceContent apply: %v", err)
	}
	if !applied || written.Content != updated || written.Size != len(updated) {
		t.Fatalf("unexpected write result: applied=%v info=%+v", applied, written)
	}
	raw := m.EffectiveRaw()
	if len(raw.DNS.NameServer) == 0 || raw.DNS.NameServer[0] != "1.1.1.1" {
		t.Fatalf("updated local source was not applied: nameserver=%v", raw.DNS.NameServer)
	}
	backups, err = m.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	if len(backups) != 1 || backups[0].Kind != BackupKindConfigSource || backups[0].Reason != "before-edit" {
		t.Fatalf("expected before-edit config-source backup, got %+v", backups)
	}
	oldRecord, err := m.GetBackup(backups[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldRecord.Content != phase3LocalYAML {
		t.Fatal("before-edit backup did not preserve previous content")
	}

	// apply=false writes the file but keeps the current runtime unchanged
	notAppliedContent := strings.Replace(updated, "- 1.1.1.1", "- 8.8.8.8", 1)
	if _, applied, err := m.WriteSourceContent(context.Background(), "local", notAppliedContent, false); err != nil {
		t.Fatalf("WriteSourceContent apply=false: %v", err)
	} else if applied {
		t.Fatal("apply=false should not apply active config")
	}
	if got := m.EffectiveRaw().DNS.NameServer[0]; got != "1.1.1.1" {
		t.Fatalf("apply=false unexpectedly changed runtime: %s", got)
	}
	if disk, _ := os.ReadFile(localPath); string(disk) != notAppliedContent {
		t.Fatal("apply=false did not write local file")
	}

	// remote sources are read-only and preview cached snapshots
	if err := m.UpdateSource(config.ConfigSource{
		Name: "remote",
		Type: config.ConfigSourceRemote,
		URL:  "https://example.com/sub",
	}); err != nil {
		t.Fatalf("UpdateSource remote: %v", err)
	}
	if _, err := m.ReadSourceContent("remote"); err == nil {
		t.Fatal("expected missing remote snapshot error")
	}
	if _, _, err := m.WriteSourceContent(context.Background(), "remote", phase3LocalYAML, false); err == nil ||
		!strings.Contains(err.Error(), "read-only") {
		t.Fatalf("expected remote source to be read-only, got %v", err)
	}
	meta := configsource.RemoteMeta{
		Name:                 "remote",
		SourceType:           configsource.CacheSourceRemote,
		URLHash:              configsource.URLHash("https://example.com/sub"),
		UpdatedAt:            time.Now().Add(-time.Minute),
		CheckedAt:            time.Now(),
		Size:                 len(phase3LocalYAML),
		SHA256:               configsource.ContentSHA256([]byte(phase3LocalYAML)),
		SubscriptionUserInfo: "upload=1; download=2; total=10; expire=2000000000",
	}
	if err := configsource.WriteRemoteCache(m.homeDir, "remote", []byte(phase3LocalYAML), meta); err != nil {
		t.Fatalf("seed remote cache: %v", err)
	}
	snapshot, err := m.ReadSourceContent("remote")
	if err != nil {
		t.Fatalf("ReadSourceContent remote: %v", err)
	}
	if !snapshot.ReadOnly || !snapshot.Snapshot || snapshot.Content != phase3LocalYAML ||
		snapshot.SHA256 != meta.SHA256 || snapshot.SubscriptionUserInfo != meta.SubscriptionUserInfo {
		t.Fatalf("unexpected remote snapshot info: %+v", snapshot)
	}
}

func TestManagerDiffConfig(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	svc, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	// Release mode/port/TUN local overrides so the diff can observe source-level
	// changes in those sections.
	svc.Mode = nil
	svc.MixedPort = nil
	svc.LogLevel = nil
	svc.Tun = nil
	if err := m.UpdateServiceConfigAndApply(context.Background(), svc, false); err != nil {
		t.Fatalf("reset local overrides for diff test: %v", err)
	}

	candidate := `mixed-port: 17911
mode: direct
log-level: silent
dns:
  enable: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  nameserver:
    - 1.1.1.1
tun:
  enable: true
  stack: mixed
proxies:
  - name: a
    type: http
    server: 127.0.0.1
    port: 8080
  - name: c
    type: http
    server: 127.0.0.1
    port: 8082
proxy-groups:
  - name: g
    type: select
    proxies: [a, c, DIRECT]
rules:
  - DOMAIN,example.com,a
  - DOMAIN,new.com,c
  - MATCH,DIRECT
proxy-providers:
  newprov:
    type: http
    url: https://example.com/new.yaml
    path: ./new.yaml
    interval: 3600
rule-providers:
  newrule:
    type: http
    behavior: classical
    url: https://example.com/newrule.yaml
    path: ./newrule.yaml
`
	diff, err := m.DiffConfig(context.Background(), DiffRequest{Payload: candidate})
	if err != nil {
		t.Fatalf("DiffConfig: %v", err)
	}
	if !diff.Changed || diff.Candidate == nil || diff.Candidate.Kind != "payload" {
		t.Fatalf("unexpected diff header: %+v", diff)
	}
	if !diff.Mode.Changed || diff.Mode.From != "rule" || diff.Mode.To != "direct" {
		t.Fatalf("unexpected mode diff: %+v", diff.Mode)
	}
	if !diff.Ports.Changed || len(diff.Ports.Fields) != 1 || diff.Ports.Fields[0].Field != "mixed-port" {
		t.Fatalf("unexpected ports diff: %+v", diff.Ports)
	}
	foundTun := false
	for _, field := range diff.Tun.Fields {
		if field.Field == "enable" {
			foundTun = true
		}
	}
	if !diff.Tun.Changed || !foundTun {
		t.Fatalf("expected tun enable diff, got %+v", diff.Tun)
	}
	foundDNSFields := map[string]bool{}
	for _, field := range diff.DNS.Fields {
		foundDNSFields[field.Field] = true
	}
	if !diff.DNS.Changed || !foundDNSFields["enhanced-mode"] || !foundDNSFields["nameserver"] {
		t.Fatalf("expected DNS changes, got %+v", diff.DNS)
	}
	if diff.Proxies.FromCount != 2 || diff.Proxies.ToCount != 2 || diff.Proxies.AddedCount != 1 ||
		diff.Proxies.RemovedCount != 1 || diff.Proxies.Added[0] != "c" || diff.Proxies.Removed[0] != "b" {
		t.Fatalf("unexpected proxy diff: %+v", diff.Proxies)
	}
	if diff.ProxyGroups.ChangedCount != 1 || diff.ProxyGroups.Changed[0] != "g" {
		t.Fatalf("unexpected proxy group diff: %+v", diff.ProxyGroups)
	}
	if diff.Rules.FromCount != 2 || diff.Rules.ToCount != 3 || diff.Rules.AddedCount != 1 ||
		diff.Rules.RemovedCount != 0 || diff.Rules.Added[0] != "DOMAIN,new.com,c" {
		t.Fatalf("unexpected rules diff: %+v", diff.Rules)
	}
	if diff.Providers.ProxyProviders.AddedCount != 1 || diff.Providers.ProxyProviders.Added[0] != "newprov" ||
		diff.Providers.RuleProviders.AddedCount != 1 || diff.Providers.RuleProviders.Added[0] != "newrule" {
		t.Fatalf("unexpected provider diff: %+v", diff.Providers)
	}

	same, err := m.DiffConfig(context.Background(), DiffRequest{Source: "local"})
	if err != nil {
		t.Fatalf("DiffConfig source: %v", err)
	}
	if same.Changed || same.Candidate == nil || same.Candidate.Kind != "source" || same.Candidate.Name != "local" {
		t.Fatalf("expected no diff for current source, got %+v", same)
	}

	if _, err := m.DiffConfig(context.Background(), DiffRequest{}); err == nil {
		t.Fatal("expected empty diff request to fail")
	}
	if _, err := m.DiffConfig(context.Background(), DiffRequest{Payload: candidate, Source: "local"}); err == nil {
		t.Fatal("expected multiple diff inputs to fail")
	}
}

func TestManagerBackupAndRestore(t *testing.T) {
	m, localPath := setupPhase3Manager(t, phase3LocalYAML)

	created, err := m.CreateLocalBackups("manual")
	if err != nil {
		t.Fatalf("CreateLocalBackups: %v", err)
	}
	if len(created) != 2 {
		t.Fatalf("expected 2 local backups, got %+v", created)
	}
	var initialClash *BackupMeta
	for i := range created {
		if created[i].Kind == BackupKindClashConfig {
			initialClash = &created[i]
		}
	}
	if initialClash == nil {
		t.Fatal("missing clash-config backup")
	}
	record, err := m.GetBackup(initialClash.ID)
	if err != nil {
		t.Fatalf("GetBackup: %v", err)
	}
	if record.Content != phase3LocalYAML || record.SHA256 != initialClash.SHA256 {
		t.Fatal("backup content/hash mismatch")
	}

	updated := strings.Replace(phase3LocalYAML, "- 223.5.5.5", "- 8.8.8.8", 1)
	if _, _, err := m.WriteSourceContent(context.Background(), "local", updated, true); err != nil {
		t.Fatalf("WriteSourceContent: %v", err)
	}
	if got := m.EffectiveRaw().DNS.NameServer[0]; got != "8.8.8.8" {
		t.Fatalf("expected updated DNS before restore, got %s", got)
	}
	restored, applied, err := m.RestoreBackup(context.Background(), initialClash.ID)
	if err != nil {
		t.Fatalf("RestoreBackup clash: %v", err)
	}
	if restored.ID != initialClash.ID || !applied {
		t.Fatalf("unexpected restore result: %+v applied=%v", restored, applied)
	}
	disk, _ := os.ReadFile(localPath)
	if string(disk) != phase3LocalYAML || m.EffectiveRaw().DNS.NameServer[0] != "223.5.5.5" {
		t.Fatalf("clash backup was not restored/applied: disk=%q nameserver=%v", disk, m.EffectiveRaw().DNS.NameServer)
	}
	backups, err := m.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	foundBeforeRestore := false
	for _, backup := range backups {
		if backup.Reason == "before-restore" && backup.Kind == BackupKindClashConfig {
			foundBeforeRestore = true
		}
	}
	if !foundBeforeRestore {
		t.Fatalf("expected before-restore snapshot, got %+v", backups)
	}

	// service-config backup restore
	serviceBackup, err := m.addBackup(BackupKindServiceConfig, ServiceFileName, "", "manual-service", []byte(mustReadFile(t, m.servicePath)))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	svc.Secret = "changed-secret"
	if err := m.UpdateServiceConfigAndApply(context.Background(), svc, true); err != nil {
		t.Fatalf("change service config: %v", err)
	}
	if m.Service().Secret != "changed-secret" {
		t.Fatal("service secret was not changed")
	}
	if _, applied, err := m.RestoreBackup(context.Background(), serviceBackup.ID); err != nil {
		t.Fatalf("RestoreBackup service: %v", err)
	} else if !applied {
		t.Fatal("service backup restore should apply")
	}
	if m.Service().Secret == "changed-secret" {
		t.Fatal("service backup restore did not revert secret")
	}

	// import/export/delete
	imported, err := m.ImportBackup(BackupImport{
		Kind:     BackupKindClashConfig,
		Filename: "imported.yaml",
		Content:  phase3LocalYAML,
	})
	if err != nil {
		t.Fatalf("ImportBackup: %v", err)
	}
	if imported.Kind != BackupKindClashConfig || imported.Reason != "imported" {
		t.Fatalf("unexpected imported meta: %+v", imported)
	}
	if _, err := m.ImportBackup(BackupImport{
		Kind:     BackupKindClashConfig,
		Filename: "bad.yaml",
		Content:  "mixed-port: nope\n",
	}); err == nil {
		t.Fatal("expected invalid imported backup to be rejected")
	}
	if err := m.DeleteBackup(imported.ID); err != nil {
		t.Fatalf("DeleteBackup: %v", err)
	}
	if _, err := m.GetBackup(imported.ID); err == nil {
		t.Fatal("deleted backup should be gone")
	}

	// downloaded config-source backup wrappers can be imported and restored
	allBackups, err := m.ListBackups()
	if err != nil {
		t.Fatal(err)
	}
	var sourceBackup *BackupMeta
	for i := range allBackups {
		if allBackups[i].Kind == BackupKindConfigSource && allBackups[i].Reason == "before-edit" {
			sourceBackup = &allBackups[i]
			break
		}
	}
	if sourceBackup == nil {
		t.Fatalf("expected before-edit config-source backup, got %+v", allBackups)
	}
	sourceRecord, err := m.GetBackup(sourceBackup.ID)
	if err != nil {
		t.Fatal(err)
	}
	importedSource, err := m.ImportBackup(BackupImport{
		Kind:     sourceRecord.Kind,
		Filename: sourceRecord.Filename,
		Source:   sourceRecord.Source,
		Content:  sourceRecord.Content,
	})
	if err != nil {
		t.Fatalf("ImportBackup config-source: %v", err)
	}
	if importedSource.Kind != BackupKindConfigSource || importedSource.Source != "local" || importedSource.Reason != "imported" {
		t.Fatalf("unexpected imported source backup meta: %+v", importedSource)
	}
	if _, err := m.ImportBackup(BackupImport{
		Kind:    BackupKindConfigSource,
		Source:  "missing-source",
		Content: phase3LocalYAML,
	}); err != nil {
		t.Fatalf("config-source backup should be importable before its source exists: %v", err)
	}
	if _, applied, err := m.RestoreBackup(context.Background(), importedSource.ID); err != nil {
		t.Fatalf("restore imported config-source backup: %v", err)
	} else if !applied {
		t.Fatal("restoring active local source backup should apply")
	}
	if err := m.DeleteBackup(importedSource.ID); err != nil {
		t.Fatalf("DeleteBackup imported source: %v", err)
	}
}

func TestManagerEffectiveRawAfterRuntimeDelta(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	svc, err := m.CloneService()
	if err != nil {
		t.Fatal(err)
	}
	if !svc.ResetOverride("mode") {
		t.Fatal("failed to reset mode override")
	}
	if err := m.UpdateServiceConfigAndApply(context.Background(), svc, true); err != nil {
		t.Fatalf("reset mode apply: %v", err)
	}
	if m.EffectiveRaw().Mode.String() != "rule" {
		t.Fatalf("expected source mode rule after reset, got %s", m.EffectiveRaw().Mode.String())
	}
	mode := tunnel.Direct
	if err := m.UpdateServiceOverrides(func(svc *config.ServiceConfig) {
		svc.Mode = &mode
		svc.MarkOverride("mode")
	}); err != nil {
		t.Fatalf("UpdateServiceOverrides mode: %v", err)
	}
	// Before syncing, the cached effective raw still reflects the old mode.
	if m.EffectiveRaw().Mode.String() != "rule" {
		t.Fatalf("expected stale raw before sync, got %s", m.EffectiveRaw().Mode.String())
	}
	m.mu.Lock()
	m.applyRuntimeDeltaLocked(&config.ServiceConfig{Mode: &mode})
	m.mu.Unlock()
	if m.EffectiveRaw().Mode.String() != "direct" {
		t.Fatalf("runtime patch did not apply mode: %s", m.EffectiveRaw().Mode.String())
	}
}

func TestManagerTestSourceAndRename(t *testing.T) {
	m, localPath := setupPhase3Manager(t, phase3LocalYAML)

	localResult, err := m.TestSource(context.Background(), config.ConfigSource{
		Name: "test-local",
		Type: config.ConfigSourceLocal,
		Path: "clash-config.yaml",
	})
	if err != nil {
		t.Fatalf("TestSource local: %v", err)
	}
	if localResult.Size != len(phase3LocalYAML) || localResult.SHA256 == "" {
		t.Fatalf("unexpected local test result: %+v", localResult)
	}
	badPath := filepath.Join(m.homeDir, "bad.yaml")
	if err := os.WriteFile(badPath, []byte("mixed-port: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.TestSource(context.Background(), config.ConfigSource{
		Name: "bad-local",
		Type: config.ConfigSourceLocal,
		Path: "bad.yaml",
	}); err == nil {
		t.Fatal("expected invalid local YAML test to fail")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=100; expire=2000000000")
		_, _ = w.Write([]byte(phase3LocalYAML))
	}))
	defer server.Close()
	remoteResult, err := m.TestSource(context.Background(), config.ConfigSource{
		Name:    "remote-test",
		Type:    config.ConfigSourceRemote,
		URL:     server.URL,
		Timeout: 5,
	})
	if err != nil {
		t.Fatalf("TestSource remote: %v", err)
	}
	if remoteResult.Size != len(phase3LocalYAML) ||
		!strings.Contains(remoteResult.SubscriptionUserInfo, "total=100") {
		t.Fatalf("unexpected remote test result: %+v", remoteResult)
	}
	if _, err := os.Stat(configsource.SnapshotPath(m.homeDir, "__connection_test__")); !os.IsNotExist(err) {
		t.Fatalf("source test should not write cache snapshot, got %v", err)
	}

	// invalid remote YAML should also fail validation
	badServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("mixed-port: nope\n"))
	}))
	defer badServer.Close()
	if _, err := m.TestSource(context.Background(), config.ConfigSource{
		Name: "remote-bad",
		Type: config.ConfigSourceRemote,
		URL:  badServer.URL,
	}); err == nil {
		t.Fatal("expected invalid remote YAML test to fail")
	}

	// rename active local source and preserve access to its content
	if err := m.RenameSource("local", "main"); err != nil {
		t.Fatalf("RenameSource local: %v", err)
	}
	svc := m.Service()
	if svc.ActiveConfigSource != "main" {
		t.Fatalf("expected active source main, got %q", svc.ActiveConfigSource)
	}
	if _, ok := svc.FindSource("local"); ok {
		t.Fatal("old source name should not exist")
	}
	if m.CurrentSource() != "main" {
		t.Fatalf("expected current source main, got %q", m.CurrentSource())
	}
	if data, err := m.ResolveActive(); err != nil || string(data) != phase3LocalYAML {
		t.Fatalf("ResolveActive after rename: %v %q", err, data)
	}
	if disk, _ := os.ReadFile(localPath); string(disk) != phase3LocalYAML {
		t.Fatal("rename changed local file content")
	}
	if err := m.RenameSource("main", "main"); err != nil {
		t.Fatalf("same-name rename should succeed: %v", err)
	}
	if err := m.RenameSource("main", "bad/name"); err == nil {
		t.Fatal("rename with separator should fail")
	}

	// remote cache metadata moves with rename
	if err := m.UpdateSource(config.ConfigSource{
		Name: "sub",
		Type: config.ConfigSourceRemote,
		URL:  "https://example.com/sub",
	}); err != nil {
		t.Fatal(err)
	}
	meta := configsource.RemoteMeta{
		Name:       "sub",
		SourceType: configsource.CacheSourceRemote,
		URLHash:    configsource.URLHash("https://example.com/sub"),
		UpdatedAt:  time.Now(),
		CheckedAt:  time.Now(),
	}
	if err := configsource.WriteRemoteCache(m.homeDir, "sub", []byte(phase3LocalYAML), meta); err != nil {
		t.Fatal(err)
	}
	if err := m.RenameSource("sub", "sub2"); err != nil {
		t.Fatalf("RenameSource sub: %v", err)
	}
	if _, _, err := configsource.ReadRemoteCache(m.homeDir, "sub2"); err != nil {
		t.Fatalf("renamed cache not found: %v", err)
	}
	if _, _, err := configsource.ReadRemoteCache(m.homeDir, "sub"); !os.IsNotExist(err) {
		t.Fatalf("old cache should be moved, got %v", err)
	}
	if err := m.RenameSource("sub2", "main"); err == nil {
		t.Fatal("rename to existing source should fail")
	}
}

func TestManagerSourceErrorHistoryAndNextRefresh(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	var fail bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail {
			http.Error(w, "upstream error", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(phase3LocalYAML))
	}))
	defer server.Close()
	if err := m.UpdateSource(config.ConfigSource{
		Name:     "remote",
		Type:     config.ConfigSourceRemote,
		URL:      server.URL,
		Interval: 3600,
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.ActivateSource(context.Background(), "remote"); err != nil {
		t.Fatalf("ActivateSource: %v", err)
	}
	statuses := m.SourcesStatus()
	var remoteStatus *SourceStatus
	for i := range statuses {
		if statuses[i].Name == "remote" {
			remoteStatus = &statuses[i]
		}
	}
	if remoteStatus == nil || remoteStatus.NextRefreshAt == nil || !remoteStatus.Active {
		t.Fatalf("expected nextRefreshAt for active remote source, got %+v", remoteStatus)
	}
	fail = true
	if err := m.RefreshSource(context.Background(), "remote"); err == nil {
		t.Fatal("expected refresh failure")
	}
	statuses = m.SourcesStatus()
	remoteStatus = nil
	for i := range statuses {
		if statuses[i].Name == "remote" {
			remoteStatus = &statuses[i]
		}
	}
	if remoteStatus == nil || remoteStatus.LastError == "" || remoteStatus.LastErrorAt == nil ||
		len(remoteStatus.ErrorHistory) == 0 {
		t.Fatalf("expected refresh error history, got %+v", remoteStatus)
	}
}

func TestManagerActivateFailurePreservesCurrent(t *testing.T) {
	m, localPath := setupPhase3Manager(t, phase3LocalYAML)
	if err := os.WriteFile(filepath.Join(m.homeDir, "broken.yaml"), []byte("mixed-port: nope\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := m.UpdateSource(config.ConfigSource{
		Name: "broken",
		Type: config.ConfigSourceLocal,
		Path: "broken.yaml",
	}); err != nil {
		t.Fatal(err)
	}
	if err := m.ActivateSource(context.Background(), "broken"); err == nil {
		t.Fatal("expected activation of invalid source to fail")
	}
	if m.Service().ActiveConfigSource != "local" || m.CurrentSource() != "local" {
		t.Fatalf("failed activation changed active source: svc=%q current=%q",
			m.Service().ActiveConfigSource, m.CurrentSource())
	}
	saved, err := config.LoadServiceConfig(m.servicePath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.ActiveConfigSource != "local" {
		t.Fatalf("failed activation persisted active source %q", saved.ActiveConfigSource)
	}
	if raw := m.EffectiveRaw(); raw == nil || raw.Mode.String() != "rule" {
		t.Fatalf("failed activation changed effective config: %+v", raw)
	}
	if disk, _ := os.ReadFile(localPath); string(disk) != phase3LocalYAML {
		t.Fatal("failed activation modified local config file")
	}
	statuses := m.SourcesStatus()
	foundError := false
	for i := range statuses {
		if statuses[i].Name == "broken" && statuses[i].LastError != "" {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("expected failed activation to record source error: %+v", statuses)
	}
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
