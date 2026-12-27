package route

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	githubhttp "github.com/metacubex/http"
	"github.com/metacubex/http/httptest"

	mihomoConfig "github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/configmanager"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/tunnel"
)

func TestConfigSchemaExtendedTunAndTuicFields(t *testing.T) {
	payload := `{
		"tun": {
			"exclude-src-port": [53, 5353],
			"exclude-src-port-range": ["1000:2000"],
			"exclude-dst-port": [443],
			"exclude-dst-port-range": ["3000:4000"]
		},
		"tuic-server": {
			"client-auth-type": "require-and-verify",
			"client-auth-cert": "ca.pem",
			"ech-key": "ech.pem",
			"max-datagram-frame-size": 1400,
			"mux-option": {
				"padding": true,
				"brutal": {"enabled": true, "up": "1 Mbps", "down": "2 Mbps"}
			}
		}
	}`
	var schema configSchema
	if err := json.Unmarshal([]byte(payload), &schema); err != nil {
		t.Fatalf("decode config schema: %v", err)
	}
	tun := pointerOrDefaultTun(schema.Tun, LC.Tun{Enable: true})
	if !tun.Enable || len(tun.ExcludeSrcPort) != 2 || tun.ExcludeSrcPort[1] != 5353 ||
		len(tun.ExcludeSrcPortRange) != 1 || tun.ExcludeSrcPortRange[0] != "1000:2000" ||
		len(tun.ExcludeDstPort) != 1 || tun.ExcludeDstPort[0] != 443 ||
		len(tun.ExcludeDstPortRange) != 1 || tun.ExcludeDstPortRange[0] != "3000:4000" {
		t.Fatalf("unexpected tun fields: %+v", tun)
	}
	tuic := pointerOrDefaultTuicServer(schema.TuicServer, LC.TuicServer{Enable: true})
	if !tuic.Enable || tuic.ClientAuthType != "require-and-verify" || tuic.ClientAuthCert != "ca.pem" ||
		tuic.EchKey != "ech.pem" || tuic.MaxDatagramFrameSize != 1400 ||
		!tuic.MuxOption.Padding || !tuic.MuxOption.Brutal.Enabled ||
		tuic.MuxOption.Brutal.Up != "1 Mbps" || tuic.MuxOption.Brutal.Down != "2 Mbps" {
		t.Fatalf("unexpected tuic fields: %+v", tuic)
	}
}

func TestConfigSchemaPartialTuicPatchKeepsExtendedFields(t *testing.T) {
	var schema configSchema
	if err := json.Unmarshal([]byte(`{"tuic-server":{"max-datagram-frame-size":1300}}`), &schema); err != nil {
		t.Fatalf("decode partial TUIC patch: %v", err)
	}
	def := LC.TuicServer{
		Enable:               true,
		Listen:               "0.0.0.0:443",
		Token:                []string{"token"},
		ClientAuthType:       "require-and-verify",
		ClientAuthCert:       "ca.pem",
		EchKey:               "ech.pem",
		MaxDatagramFrameSize: 1400,
	}
	def.MuxOption.Padding = true
	got := pointerOrDefaultTuicServer(schema.TuicServer, def)
	if !got.Enable || got.Listen != "0.0.0.0:443" || len(got.Token) != 1 ||
		got.ClientAuthType != "require-and-verify" || got.ClientAuthCert != "ca.pem" ||
		got.EchKey != "ech.pem" || !got.MuxOption.Padding || got.MaxDatagramFrameSize != 1300 {
		t.Fatalf("partial TUIC patch lost extended fields: %+v", got)
	}
}

func setupExplicitManagerForRouteTest(t *testing.T) *configmanager.Manager {
	t.Helper()
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	t.Cleanup(func() { C.SetHomeDir(oldHome) })

	m, err := configmanager.New(configmanager.Options{
		HomeDir:          home,
		DefaultLocalPath: filepath.Join(home, "clash-config.yaml"),
		Explicit:         true,
		ExplicitBytes:    []byte("mixed-port: 0\nmode: rule\nlog-level: silent\nrules:\n  - MATCH,DIRECT\n"),
	})
	if err != nil {
		t.Fatalf("New explicit: %v", err)
	}
	t.Cleanup(m.Stop)
	m.SetApplier(func(clashBytes []byte, svc *mihomoConfig.ServiceConfig) error {
		_, err := mihomoConfig.ParseWithService(clashBytes, svc)
		return err
	})
	if _, err := m.ResolveActive(); err != nil {
		t.Fatalf("ResolveActive: %v", err)
	}
	previous := configmanager.Current()
	configmanager.SetCurrent(m)
	t.Cleanup(func() { configmanager.SetCurrent(previous) })
	return m
}

func TestExplicitModeSourceRoutesReturn409(t *testing.T) {
	setupExplicitManagerForRouteTest(t)
	handler := configSourceRouter()
	for _, path := range []string{"/local/refresh", "/local/activate"} {
		req := httptest.NewRequest(githubhttp.MethodPost, path, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != githubhttp.StatusConflict {
			t.Fatalf("%s: expected 409 in explicit mode, got %d: %s", path, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(githubhttp.MethodPut, "/local?activate=true", strings.NewReader(`{"type":"local","path":"other.yaml"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != githubhttp.StatusConflict {
		t.Fatalf("update+activate: expected 409 in explicit mode, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHealthReportUnixPipeSecurity(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "mihomo.sock")
	yamlText := "mixed-port: 0\nmode: rule\nlog-level: silent\nexternal-controller-unix: " + socketPath + "\nrules:\n  - MATCH,DIRECT\n"
	setupPhase5Manager(t, yamlText)
	report := buildHealthReport()
	if report.Security.RiskLevel != "ok" || report.Security.Exposed {
		t.Fatalf("unexpected security risk for local-only control plane: %+v", report.Security)
	}
	foundUnix := false
	for _, check := range report.Security.Checks {
		if check.Name == "Unix Socket" {
			foundUnix = true
			if check.SecretApplicable || check.Risk == "error" {
				t.Fatalf("Unix socket should not require secret: %+v", check)
			}
		}
	}
	if !foundUnix {
		t.Fatalf("expected Unix Socket check, got %+v", report.Security.Checks)
	}
	for _, rec := range report.Security.Recommendations {
		if strings.Contains(rec, "设置强 API 密钥") {
			t.Fatalf("Unix-only control plane should not recommend secret: %+v", report.Security.Recommendations)
		}
	}
	if !strings.Contains(strings.Join(report.Security.Recommendations, ";"), "Unix Socket / Named Pipe") {
		t.Fatalf("expected local-only security recommendation, got %+v", report.Security.Recommendations)
	}
}

func TestValidateServiceOverridesRejectsInvalidNumbers(t *testing.T) {
	negative := -1
	zero := 0
	invalidDNS := mihomoConfig.RawDNS{FakeIPTTL: negative}
	invalidNTP := mihomoConfig.RawNTP{Port: 70000, Interval: 30}
	cases := []*serviceOverridesUpdate{
		{RoutingMark: &negative},
		{KeepAliveIdle: &negative},
		{GeoUpdateInterval: &zero},
		{DNS: &invalidDNS},
		{NTP: &invalidNTP},
	}
	for index, update := range cases {
		if err := validateServiceOverrides(update); err == nil {
			t.Fatalf("case %d: expected invalid service override to be rejected", index)
		}
	}
	validInterval := 24
	if err := validateServiceOverrides(&serviceOverridesUpdate{GeoUpdateInterval: &validInterval}); err != nil {
		t.Fatalf("valid service override rejected: %v", err)
	}
}

func TestValidateGeneralPatchNumericRanges(t *testing.T) {
	zero := 0
	negative := -1
	negative64 := int64(-1)
	cases := []struct {
		name  string
		patch *configSchema
		field string
	}{
		{"geo interval", &configSchema{GeoUpdateInterval: &zero}, "geo-update-interval"},
		{"tun file descriptor", &configSchema{Tun: &tunSchema{FileDescriptor: &negative}}, "tun.file-descriptor"},
		{"tun udp timeout", &configSchema{Tun: &tunSchema{UDPTimeout: &negative64}}, "tun.udp-timeout"},
		{"tuic cwnd", &configSchema{TuicServer: &tuicServerSchema{CWND: &negative}}, "tuic-server.cwnd"},
	}
	for _, tc := range cases {
		err := validateGeneralPatch(tc.patch)
		if err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("%s: expected error mentioning %q, got %v", tc.name, tc.field, err)
		}
	}
}

func TestDNSStatusAndQueryValidation(t *testing.T) {
	req := httptest.NewRequest(githubhttp.MethodGet, "/dns/query", nil)
	rec := httptest.NewRecorder()
	queryDNS(rec, req)
	if rec.Code != githubhttp.StatusBadRequest {
		t.Fatalf("expected empty DNS query to return 400, got %d: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(githubhttp.MethodGet, "/dns/query?name=example.com&type=BAD", nil)
	rec = httptest.NewRecorder()
	queryDNS(rec, req)
	if rec.Code != githubhttp.StatusBadRequest {
		t.Fatalf("expected invalid DNS query type to return 400, got %d", rec.Code)
	}

	req = httptest.NewRequest(githubhttp.MethodGet, "/dns/status", nil)
	rec = httptest.NewRecorder()
	getDNSStatus(rec, req)
	if rec.Code != githubhttp.StatusOK {
		t.Fatalf("getDNSStatus status %d: %s", rec.Code, rec.Body.String())
	}
	for _, field := range []string{
		`"ipv6-timeout"`,
		`"proxy-server-nameserver-policy"`,
		`"direct-nameserver-follow-policy"`,
		`"direct-follow-policy"`,
	} {
		if !strings.Contains(rec.Body.String(), field) {
			t.Errorf("DNS status missing %s: %s", field, rec.Body.String())
		}
	}
}

func TestSplitStructuredLogFields(t *testing.T) {
	message, fields := splitStructuredLog("[Proxy] connected rAddr=[::1]:443 lAddr=127.0.0.1:1234 packetLength=53")
	if message != "connected rAddr=[::1]:443 lAddr=127.0.0.1:1234 packetLength=53" {
		t.Fatalf("unexpected message: %q", message)
	}
	got := map[string]string{}
	for _, field := range fields {
		got[field.Key] = field.Value
	}
	if got["module"] != "Proxy" || got["rAddr"] != "[::1]:443" || got["lAddr"] != "127.0.0.1:1234" || got["packetLength"] != "53" {
		t.Fatalf("unexpected structured fields: %+v", got)
	}

	_, fields = splitStructuredLog("[Test] fetch https://example.com/sub?token=url-token password=log-secret ok=1")
	got = map[string]string{}
	for _, field := range fields {
		got[field.Key] = field.Value
	}
	if got["module"] != "Test" || got["ok"] != "1" {
		t.Fatalf("unexpected plain structured fields: %+v", got)
	}
	if _, exists := got["token"]; exists {
		t.Fatalf("URL query token should not be parsed as field: %+v", got)
	}
	if _, exists := got["password"]; exists {
		t.Fatalf("sensitive log field should not be parsed: %+v", got)
	}
}

func TestGetRulesIncludesSubRuleExtra(t *testing.T) {
	const rawYAML = `mixed-port: 0
mode: rule
log-level: silent
proxies:
  - name: p
    type: http
    server: 127.0.0.1
    port: 8080
sub-rules:
  group1:
    - DOMAIN,sub.example.com,p
rules:
  - SUB-RULE,(NETWORK,TCP),group1
  - MATCH,DIRECT
`
	cfg, err := mihomoConfig.Parse([]byte(rawYAML))
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	oldRules, oldSubRules, oldRuleProviders := tunnel.UpdateRules(cfg.Rules, cfg.SubRules, cfg.RuleProviders)
	t.Cleanup(func() {
		tunnel.UpdateRules(oldRules, oldSubRules, oldRuleProviders)
	})

	req := httptest.NewRequest(githubhttp.MethodGet, "/rules", nil)
	rec := httptest.NewRecorder()
	getRules(rec, req)
	if rec.Code != githubhttp.StatusOK {
		t.Fatalf("getRules status %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		SubRules map[string][]Rule `json:"subRules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	items := payload.SubRules["group1"]
	if len(items) != 1 || items[0].Extra == nil {
		t.Fatalf("expected sub-rule extra data, got %+v", payload.SubRules)
	}
	if items[0].Extra.Disabled {
		t.Fatalf("sub-rule should be enabled by default: %+v", items[0].Extra)
	}
}

func TestDecodeRuleDisableUpdate(t *testing.T) {
	req := httptest.NewRequest(githubhttp.MethodPatch, "/rules/disable", strings.NewReader(`{"0":true}`))
	legacy, err := decodeRuleDisableUpdate(req)
	if err != nil || !legacy.Rules[0] {
		t.Fatalf("legacy decode failed: %+v err=%v", legacy, err)
	}
	req = httptest.NewRequest(githubhttp.MethodPatch, "/rules/disable", strings.NewReader(`{"rules":{"1":false},"subRules":{"group1":{"0":true}}}`))
	structured, err := decodeRuleDisableUpdate(req)
	if err != nil {
		t.Fatalf("structured decode failed: %v", err)
	}
	if _, ok := structured.Rules[1]; !ok || !structured.SubRules["group1"][0] {
		t.Fatalf("unexpected structured update: %+v", structured)
	}
}
