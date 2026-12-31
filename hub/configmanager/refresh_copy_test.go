package configmanager

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
)

func TestRefreshComparesWithRunningConfig(t *testing.T) {
	ctx := context.Background()
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	const body = "rules: ['MATCH,DIRECT']\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == "v1" {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", "v1")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()
	src := config.ConfigSource{Name: "remote", Type: config.ConfigSourceRemote, URL: server.URL}
	if err := m.SaveAndActivateSource(ctx, src, ""); err != nil {
		t.Fatal(err)
	}
	applies := 0
	m.SetApplier(func([]byte, *config.ServiceConfig) error { applies++; return nil })
	before := m.EffectiveRaw()
	meta, _ := configsource.ReadRemoteMeta(m.HomeDir(), src.Name)
	diff, err := m.DiffConfig(ctx, DiffRequest{Source: src.Name})
	if err != nil {
		t.Fatal(err)
	}
	if applied, err := m.RefreshPreviewWithResult(ctx, src.Name, diff.PreviewID); err != nil || applied {
		t.Fatalf("unchanged preview applied=%v, err=%v", applied, err)
	}
	if _, err := m.RefreshPreviewWithResult(ctx, src.Name, diff.PreviewID); !errors.Is(err, ErrPreviewExpired) {
		t.Fatalf("unchanged confirmation replay: %v", err)
	}
	after, ok := configsource.ReadRemoteMeta(m.HomeDir(), src.Name)
	if !ok || !after.CheckedAt.After(meta.CheckedAt) || !after.UpdatedAt.Equal(meta.UpdatedAt) {
		t.Fatalf("unexpected refresh metadata: %+v -> %+v", meta, after)
	}
	// Losing the snapshot forces an HTTP 200. Identical bytes are still a no-op.
	if err := configsource.DeleteRemoteCache(m.HomeDir(), src.Name); err != nil {
		t.Fatal(err)
	}
	if err := m.RefreshSource(ctx, src.Name); err != nil || applies != 0 || before != m.EffectiveRaw() {
		t.Fatalf("identical response reapplied %d times: %v", applies, err)
	}
	if _, _, err := configsource.ReadRemoteCache(m.HomeDir(), src.Name); err != nil {
		t.Fatal(err)
	}
	m.SetTemporaryConfig([]byte("rules: ['MATCH,REJECT']\n"))
	if applied, err := m.RefreshPreviewWithResult(ctx, src.Name, ""); err != nil || !applied || applies != 1 {
		t.Fatalf("304 must replace temporary config, applied=%v err=%v", applied, err)
	}
	if err := m.EditService(ctx, false, func(s *config.ServiceConfig) error {
		ua := "pending"
		s.GlobalUA = &ua
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if applied, err := m.RefreshPreviewWithResult(ctx, src.Name, ""); err != nil || !applied || applies != 2 || m.EffectiveRaw().GlobalUA != "pending" {
		t.Fatalf("304 with pending settings, applied=%v err=%v", applied, err)
	}
	if err := m.ReloadPreview(ctx, ""); err != nil || applies != 3 {
		t.Fatalf("forced reload: calls=%d err=%v", applies, err)
	}
}

func TestCopyLocalSourceIsIndependent(t *testing.T) {
	ctx := context.Background()
	m, original := setupPhase3Manager(t, phase3LocalYAML)
	dst := config.ConfigSource{Name: "copy", Type: config.ConfigSourceLocal, Path: "copy.yaml"}
	path := filepath.Join(m.HomeDir(), dst.Path)
	if err := m.CopyLocalSource(ctx, "local", dst, false); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != phase3LocalYAML || m.CurrentSource() != "local" {
		t.Fatalf("bad copy: %v", err)
	}
	if _, applied, err := m.WriteSourceContent(ctx, dst.Name, "rules: ['MATCH,REJECT']\n", true); err != nil || applied {
		t.Fatalf("edit applied=%v err=%v", applied, err)
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != phase3LocalYAML {
		t.Fatalf("original changed: %v", err)
	}
	other := dst
	other.Name = "second"
	other.Path = "./clash-config.yaml"
	if err := m.UpdateSource(other); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("duplicate path was accepted: %v", err)
	}
	other.Path = "occupied.yaml"
	occupied := filepath.Join(m.HomeDir(), other.Path)
	if err := os.WriteFile(occupied, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.CopyLocalSource(ctx, "local", other, false); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("copy to existing file: %v", err)
	}
	if data, err := os.ReadFile(occupied); err != nil || string(data) != "keep" {
		t.Fatal("target overwritten")
	}
	other.Path = "second.yaml"
	m.SetApplier(func([]byte, *config.ServiceConfig) error { return errors.New("refused") })
	if err := m.CopyLocalSource(ctx, "local", other, true); err == nil {
		t.Fatal("expected failed activation")
	}
	if _, ok := m.Service().FindSource(other.Name); ok {
		t.Fatal("failed copy published")
	}
	if _, err := os.Stat(filepath.Join(m.HomeDir(), other.Path)); !os.IsNotExist(err) {
		t.Fatalf("orphan copy: %v", err)
	}
	m.SetApplier(func([]byte, *config.ServiceConfig) error { return nil })
	if err := m.CopyLocalSource(ctx, "local", other, true); err != nil || m.CurrentSource() != other.Name {
		t.Fatalf("copy and activate: %v", err)
	}
}

func TestPreviewReportsNodeAndGroupOrder(t *testing.T) {
	from, to := config.DefaultRawConfig(), config.DefaultRawConfig()
	a, b := map[string]any{"name": "a"}, map[string]any{"name": "b"}
	from.Proxy = []map[string]any{a, b}
	to.Proxy = []map[string]any{b, a}
	from.ProxyGroup = to.Proxy
	to.ProxyGroup = from.Proxy
	diff := buildConfigDiff(from, to)
	if !diff.Changed || !diff.Proxies.Reordered || !diff.ProxyGroups.Reordered || diff.Proxies.ChangedCount != 0 {
		t.Fatalf("order-only change missed: %+v", diff)
	}
	if buildConfigDiff(from, from).Changed {
		t.Fatal("unchanged config reported a change")
	}
}

func TestLegacySharedFileRequiresSeparatePathBeforeEdit(t *testing.T) {
	m, path := setupPhase3Manager(t, phase3LocalYAML)
	if err := m.UpdateServiceOverrides(func(s *config.ServiceConfig) {
		s.ConfigSources = append(s.ConfigSources, config.ConfigSource{Name: "alias", Type: config.ConfigSourceLocal, Path: path})
	}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.WriteSourceContent(context.Background(), "alias", "rules: ['MATCH,REJECT']\n", false); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("write through old alias: %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != phase3LocalYAML {
		t.Fatalf("shared original changed: %v", err)
	}
}

func TestConcurrentSourceCreation(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	start := make(chan struct{})
	type result struct {
		path string
		err  error
	}
	results := make(chan result, 2)
	for _, path := range []string{"a.yaml", "b.yaml"} {
		go func(path string) {
			<-start
			src := config.ConfigSource{Name: "same", Type: config.ConfigSourceLocal, Path: path}
			results <- result{path, m.CreateSource(context.Background(), src, false)}
		}(path)
	}
	close(start)
	first, second := <-results, <-results
	if first.err != nil {
		first, second = second, first
	}
	if first.err != nil || !errors.Is(second.err, ErrSourceExists) {
		t.Fatalf("expected one conflict: %v / %v", first.err, second.err)
	}
	disk, err := config.LoadServiceConfig(m.ServicePath())
	if err != nil {
		t.Fatal(err)
	}
	if src, ok := disk.FindSource("same"); !ok || src.Path != first.path {
		t.Fatalf("winner overwritten: %+v", src)
	}
}
