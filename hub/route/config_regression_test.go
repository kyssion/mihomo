package route

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/audit"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/tunnel"
)

func TestRuleDisableIdentityAndAudit(t *testing.T) {
	const raw = "sub-rules:\n  a: ['MATCH,REJECT']\n  b: ['MATCH,REJECT']\nrules:\n" +
		"  - MATCH,REJECT\n  - MATCH,REJECT\n  - IP-CIDR,10.0.0.0/8,REJECT,no-resolve\n  - IP-CIDR,10.0.0.0/8,REJECT\n  - MATCH,DIRECT\n"
	m := setupPhase5Manager(t, raw)
	cfg, err := config.ParseWithService([]byte(raw), m.Service())
	if err != nil {
		t.Fatal(err)
	}
	old, subs, providers := tunnel.UpdateRules(cfg.Rules, cfg.SubRules, cfg.RuleProviders)
	defer tunnel.UpdateRules(old, subs, providers)
	for _, tc := range []struct {
		body   string
		code   int
		result string
	}{
		{`{"99":true}`, 400, "error"},
		{`{"subRules":{"missing":{"0":true}}}`, 400, "error"},
		{`{"subRules":{"a":{"99":true}}}`, 400, "error"},
		{`{"rules":{"1":true,"3":true},"subRules":{"b":{"0":true}}}`, 204, "ok"},
	} {
		req := httptest.NewRequest(http.MethodPatch, "/rules/disable", strings.NewReader(tc.body))
		rec := httptest.NewRecorder()
		disableRules(rec, req)
		events, _ := currentAuditStore().List(1, audit.Filter{Action: "rule.disable"})
		if rec.Code != tc.code || len(events) != 1 || events[0].Result != tc.result {
			t.Fatalf("body=%s HTTP=%d events=%+v", tc.body, rec.Code, events)
		}
	}
	saved, err := config.LoadServiceConfig(m.ServicePath())
	if err != nil {
		t.Fatal(err)
	}
	reordered := strings.Replace(raw, "rules:\n  - MATCH", "rules:\n  - DOMAIN,example.org,DIRECT\n  - MATCH", 1)
	loaded, err := config.ParseWithService([]byte(reordered), saved)
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{false, false, true, false, true, false} {
		if loaded.Rules[i].(C.RuleWrapper).IsDisabled() != want {
			t.Fatalf("wrong state for rule %d", i)
		}
	}
	if loaded.SubRules["a"][0].(C.RuleWrapper).IsDisabled() || !loaded.SubRules["b"][0].(C.RuleWrapper).IsDisabled() {
		t.Fatal("group identity lost")
	}
}

func TestPatchDoesNotPublishPendingSettings(t *testing.T) {
	m := setupPhase5Manager(t, phase5RouteYAML)
	cfg, err := config.ParseWithService([]byte(phase5RouteYAML), m.Service())
	if err != nil {
		t.Fatal(err)
	}
	paused := executor.ProxyPaused()
	executor.SetProxyEnabledInitial(false)
	defer executor.SetProxyEnabledInitial(!paused)
	executor.ApplyConfig(cfg, true)
	base := m.EffectiveRaw()
	pending := "staged"
	if err := m.EditService(context.Background(), false, func(s *config.ServiceConfig) error { s.GlobalUA = &pending; return nil }); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPatch, "/configs", strings.NewReader(`{"log-level":"warning"}`))
	rec := httptest.NewRecorder()
	patchConfigs(rec, req)
	if rec.Code != 204 {
		t.Fatalf("patch: %d %s", rec.Code, rec.Body.String())
	}
	current := m.EffectiveRaw()
	if current.GlobalUA != base.GlobalUA || current.LogLevel == base.LogLevel || current.Secret != base.Secret || *m.Service().GlobalUA != pending {
		t.Fatal("sparse patch did not preserve current and pending values")
	}
	diff, err := m.DiffConfig(context.Background(), configmanager.DiffRequest{Source: "local"})
	if err != nil || !diff.Changed || !diff.General.Changed {
		t.Fatalf("pending change missing: %v", err)
	}
}

func TestRoutingMarkBounds(t *testing.T) {
	for _, value := range []int64{-1, 0, math.MaxInt32, math.MaxUint32, math.MaxUint32 + 1} {
		var update serviceOverridesUpdate
		err := json.Unmarshal([]byte(`{"routing-mark":`+strconv.FormatInt(value, 10)+`}`), &update)
		if err == nil {
			err = validateServiceOverrides(&update)
		}
		if want := value >= 0 && value <= math.MaxUint32 && value <= math.MaxInt; (err == nil) != want {
			t.Fatalf("routing-mark %d: %v", value, err)
		}
	}
}
