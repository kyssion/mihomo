package configmanager

import (
	"path/filepath"
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	RW "github.com/metacubex/mihomo/rules/wrapper"
)

const disabledRulesYAML = `mode: rule
log-level: silent
proxies:
  - name: p
    type: http
    server: 127.0.0.1
    port: 8080
rules:
  - DOMAIN,example.com,p
  - MATCH,DIRECT
`

func TestParseWithServiceDisabledRulesAndPersist(t *testing.T) {
	svc := config.DefaultServiceConfig()
	cfg, err := config.ParseWithService([]byte(disabledRulesYAML), svc)
	if err != nil {
		t.Fatalf("initial parse: %v", err)
	}
	if len(cfg.Rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(cfg.Rules))
	}
	key := RW.RuleKey(cfg.Rules[0])
	if key == "" {
		t.Fatal("expected non-empty rule key")
	}
	if cfg.Rules[0].(C.RuleWrapper).IsDisabled() {
		t.Fatal("rule should be enabled initially")
	}

	svc.DisabledRules = []string{key}
	svcPath := filepath.Join(t.TempDir(), "service.yaml")
	if err := config.SaveServiceConfig(svcPath, svc); err != nil {
		t.Fatalf("save service config: %v", err)
	}
	loaded, err := config.LoadServiceConfig(svcPath)
	if err != nil {
		t.Fatalf("load service config: %v", err)
	}
	if len(loaded.DisabledRules) != 1 || loaded.DisabledRules[0] != key {
		t.Fatalf("disabled rules not persisted: %+v", loaded.DisabledRules)
	}

	cfg2, err := config.ParseWithService([]byte(disabledRulesYAML), loaded)
	if err != nil {
		t.Fatalf("parse with disabled rules: %v", err)
	}
	if !cfg2.Rules[0].(C.RuleWrapper).IsDisabled() {
		t.Fatal("persisted disabled rule was not applied")
	}
	if cfg2.Rules[1].(C.RuleWrapper).IsDisabled() {
		t.Fatal("unrelated rule should remain enabled")
	}
}
