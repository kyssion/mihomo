package configmanager

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
)

func TestSaveAndActivateRollback(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	ctx := context.Background()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/offline":
			http.Error(w, "offline", 503)
		case "/invalid":
			_, _ = w.Write([]byte("rules: ["))
		default:
			if r.Header.Get("X-Token") == "wrong" {
				if r.Header.Get("If-None-Match") != "" {
					w.WriteHeader(304)
					return
				}
				http.Error(w, "no", 403)
				return
			}
			w.Header().Set("ETag", "old")
			_, _ = w.Write([]byte(strings.ReplaceAll(phase3LocalYAML, "MATCH,DIRECT", "MATCH,REJECT")))
		}
	}))
	defer server.Close()
	src := config.ConfigSource{Name: "demo", Type: "remote", URL: server.URL}
	if err := m.SaveAndActivateSource(ctx, src, ""); err != nil {
		t.Fatal(err)
	}
	saved := "# preserve comments on rollback\n" + mustReadFile(t, m.servicePath)
	if err := os.WriteFile(m.servicePath, []byte(saved), 0600); err != nil {
		t.Fatal(err)
	}
	cache := mustReadFile(t, configsource.SnapshotPath(m.homeDir, "demo"))
	check := func() {
		t.Helper()
		if mustReadFile(t, m.servicePath) != saved || mustReadFile(t, configsource.SnapshotPath(m.homeDir, "demo")) != cache ||
			m.CurrentSource() != "demo" || string(m.lastBytes) != cache || m.Service().ActiveConfigSource != "demo" {
			t.Fatal("failed edit changed persisted service, cache or runtime")
		}
	}
	for _, suffix := range []string{"/offline", "/invalid", ""} {
		bad := src
		bad.URL += suffix
		if suffix == "" {
			bad.Header = map[string]string{"X-Token": "wrong"}
		}
		if err := m.SaveAndActivateSource(ctx, bad, ""); err == nil {
			t.Fatal("accepted broken edit", suffix)
		}
		check()
		bad.Name = "renamed"
		if err := m.SaveAndActivateSource(ctx, bad, "demo"); err == nil {
			t.Fatal("accepted broken rename")
		}
		check()
	}
	old := m.applier
	m.SetApplier(func([]byte, *config.ServiceConfig) error { return errors.New("reject apply") })
	bad := src
	bad.URL += "/different"
	if err := m.SaveAndActivateSource(ctx, bad, ""); err == nil {
		t.Fatal("expected applier error")
	}
	check()
	m.SetApplier(old)
	src.Name = "renamed"
	if err := m.SaveAndActivateSource(ctx, src, "demo"); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Service().FindSource("demo"); ok || m.CurrentSource() != "renamed" {
		t.Fatal("rename did not commit")
	}
}

func TestPreviewUsesSingleDownload(t *testing.T) {
	m, _ := setupPhase3Manager(t, phase3LocalYAML)
	ctx := context.Background()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1)%2 == 0 {
			_, _ = w.Write([]byte("rules: [MATCH]"))
			return
		}
		_, _ = w.Write([]byte(phase3LocalYAML))
	}))
	defer server.Close()
	if err := m.UpdateSource(config.ConfigSource{Name: "demo", Type: "remote", URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	for _, op := range []func(string) error{
		func(id string) error { return m.ActivatePreview(ctx, "demo", id) },
		func(id string) error { return m.RefreshPreview(ctx, "demo", id) },
		func(id string) error { return m.ReloadPreview(ctx, id) },
	} {
		hits.Store(0)
		diff, err := m.DiffConfig(ctx, DiffRequest{Source: "demo"})
		if err != nil {
			t.Fatal(err)
		}
		if diff.PreviewID == "" {
			t.Fatal("missing preview")
		}
		if err := op(diff.PreviewID); err != nil {
			t.Fatal(err)
		}
		if hits.Load() != 1 || string(m.lastBytes) != phase3LocalYAML {
			t.Fatal("applied a different candidate")
		}
		if err := op(diff.PreviewID); !errors.Is(err, ErrPreviewExpired) {
			t.Fatal("reused preview", err)
		}
	}
	hits.Store(0)
	if _, err := m.ResolveStartup(); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 || !m.resolveOnResume || m.CurrentSource() != "demo" {
		t.Fatal("paused startup did not use valid cache")
	}
}

func TestPreviewRejectsStaleConfirmation(t *testing.T) {
	m, path := setupPhase3Manager(t, phase3LocalYAML)
	ctx := context.Background()
	makePreview := func(req DiffRequest) string {
		t.Helper()
		diff, err := m.DiffConfig(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		return diff.PreviewID
	}
	stale := func(err error) {
		t.Helper()
		if !errors.Is(err, ErrPreviewExpired) {
			t.Fatalf("expected conflict, got %v", err)
		}
	}
	id := makePreview(DiffRequest{Source: "local"})
	if err := m.UpdateServiceOverrides(func(svc *config.ServiceConfig) { svc.Secret = "another" }); err != nil {
		t.Fatal(err)
	}
	stale(m.ActivatePreview(ctx, "local", id))
	id = makePreview(DiffRequest{Source: "local"})
	if err := os.WriteFile(path, []byte("rules: ['MATCH,REJECT']"), 0600); err != nil {
		t.Fatal(err)
	}
	stale(m.ReloadPreview(ctx, id))
	id = makePreview(DiffRequest{Payload: phase3LocalYAML})
	stale(m.ApplyTemporary(id, "", []byte("rules: []"), m.applier))
	id = makePreview(DiffRequest{Path: path})
	stale(m.ApplyTemporary(id, path, []byte(phase3LocalYAML), m.applier))
	id = makePreview(DiffRequest{Source: "local"})
	m.mu.Lock()
	m.previews[len(m.previews)-1].expires = time.Now().Add(-time.Minute)
	m.mu.Unlock()
	stale(m.ReloadPreview(ctx, id))
	id = makePreview(DiffRequest{Source: "local"})
	for i := 0; i < maxPreviews; i++ {
		makePreview(DiffRequest{Source: "local"})
	}
	stale(m.ReloadPreview(ctx, id))
	if len(m.previews) != maxPreviews {
		t.Fatal("preview retention limit")
	}
}
