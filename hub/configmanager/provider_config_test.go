package configmanager

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
)

const providerConfigLocalYAML = `mixed-port: 17910
mode: rule
log-level: silent
proxies:
  - name: p1
    type: http
    server: 127.0.0.1
    port: 8080
proxy-providers:
  main:
    type: http
    url: https://example.com/sub.yaml
    interval: 3600
    path: ./providers/sub.yaml
    filter: "^US"
    header:
      User-Agent:
        - old-agent
rule-providers:
  ruleset:
    type: http
    behavior: domain
    format: yaml
    url: https://example.com/rules.yaml
    interval: 3600
    path: ./providers/rules.yaml
rules:
  - MATCH,DIRECT
`

func TestManagerProviderConfigGetAndUpdate(t *testing.T) {
	m, localPath := setupPhase3Manager(t, providerConfigLocalYAML)

	info, err := m.GetProviderConfig("proxy", "main")
	if err != nil {
		t.Fatalf("GetProviderConfig proxy: %v", err)
	}
	if !info.Editable || info.SourceName != "local" || info.SourceType != config.ConfigSourceLocal {
		t.Fatalf("unexpected proxy provider config meta: %+v", info)
	}
	if info.Config["url"] != "https://example.com/sub.yaml" || info.Config["filter"] != "^US" {
		t.Fatalf("unexpected proxy provider config: %+v", info.Config)
	}

	ruleInfo, err := m.GetProviderConfig("rule", "ruleset")
	if err != nil {
		t.Fatalf("GetProviderConfig rule: %v", err)
	}
	if ruleInfo.Config["behavior"] != "domain" {
		t.Fatalf("unexpected rule provider config: %+v", ruleInfo.Config)
	}

	updated := map[string]any{
		"type":     "http",
		"url":      "https://example.com/sub2.yaml",
		"interval": 600,
		"path":     "./providers/sub.yaml",
		"filter":   "^JP",
		"header":   map[string]any{"User-Agent": []any{"new-agent"}},
	}
	content, applied, err := m.UpdateProviderConfig(context.Background(), "proxy", "main", updated)
	if err != nil {
		t.Fatalf("UpdateProviderConfig: %v", err)
	}
	if !applied || content == nil {
		t.Fatalf("expected provider config update to be applied, got applied=%v info=%+v", applied, content)
	}
	if !strings.Contains(content.Content, "https://example.com/sub2.yaml") ||
		!strings.Contains(content.Content, "new-agent") ||
		!strings.Contains(content.Content, "ruleset") {
		t.Fatalf("updated source content missing expected data: %s", content.Content)
	}
	after, err := m.GetProviderConfig("proxy", "main")
	if err != nil {
		t.Fatal(err)
	}
	if after.Config["url"] != "https://example.com/sub2.yaml" || after.Config["filter"] != "^JP" {
		t.Fatalf("provider config not updated: %+v", after.Config)
	}

	// Invalid provider type must fail validation and leave the file unchanged.
	before, _ := os.ReadFile(localPath)
	_, _, err = m.UpdateProviderConfig(context.Background(), "proxy", "main", map[string]any{
		"type": "bogus",
		"url":  "https://example.com/sub2.yaml",
	})
	if err == nil {
		t.Fatal("expected invalid provider type update to fail")
	}
	fileAfter, _ := os.ReadFile(localPath)
	if string(fileAfter) != string(before) {
		t.Fatal("failed provider update modified the local config source")
	}
}

func TestManagerProviderConfigReadOnlyInExplicitMode(t *testing.T) {
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	t.Cleanup(func() { C.SetHomeDir(oldHome) })
	localPath := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(localPath, []byte(providerConfigLocalYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := New(Options{
		HomeDir:          home,
		DefaultLocalPath: localPath,
		Explicit:         true,
		ExplicitBytes:    []byte(providerConfigLocalYAML),
	})
	if err != nil {
		t.Fatalf("New explicit: %v", err)
	}
	t.Cleanup(m.Stop)
	m.SetApplier(func(clashBytes []byte, svc *config.ServiceConfig) error {
		_, err := config.ParseWithService(clashBytes, svc)
		return err
	})
	if err := m.ApplyActive(context.Background()); err != nil {
		t.Fatalf("ApplyActive: %v", err)
	}

	info, err := m.GetProviderConfig("proxy", "main")
	if err != nil {
		t.Fatalf("GetProviderConfig explicit: %v", err)
	}
	if info.Editable || info.Reason == "" || info.SourceType != "explicit" {
		t.Fatalf("expected explicit mode provider config to be read-only: %+v", info)
	}
	if _, _, err := m.UpdateProviderConfig(context.Background(), "proxy", "main", map[string]any{"type": "http"}); err == nil {
		t.Fatal("expected explicit mode provider update to be rejected")
	}
}

func TestConcurrentProviderEditsPreserveBothChanges(t *testing.T) {
	m, _ := setupPhase3Manager(t, providerConfigLocalYAML)
	start := make(chan struct{})
	done := make(chan error, 2)
	for _, item := range []struct {
		kind, name string
		interval   int
	}{{"proxy", "main", 103}, {"rule", "ruleset", 204}} {
		item := item
		info, err := m.GetProviderConfig(item.kind, item.name)
		if err != nil {
			t.Fatal(err)
		}
		info.Config["interval"] = item.interval
		go func() {
			<-start
			_, _, err := m.UpdateProviderConfig(context.Background(), item.kind, item.name, info.Config)
			done <- err
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	for kind, name := range map[string]string{"proxy": "main", "rule": "ruleset"} {
		info, err := m.GetProviderConfig(kind, name)
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"proxy": "103", "rule": "204"}[kind]
		if got := fmt.Sprint(info.Config["interval"]); got != want {
			t.Errorf("interval for %s: got %s want %s", name, got, want)
		}
	}
}
