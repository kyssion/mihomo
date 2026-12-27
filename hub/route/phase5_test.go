package route

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/audit"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/log"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
)

const phase5RouteYAML = `mixed-port: 0
mode: rule
log-level: silent
external-controller: 127.0.0.1:19190
secret: old-secret
proxies:
  - name: p1
    type: http
    server: 127.0.0.1
    port: 8080
rules:
  - MATCH,DIRECT
`

func setupPhase5Manager(t *testing.T, yamlText string) *configmanager.Manager {
	t.Helper()
	oldHome := C.Path.HomeDir()
	home := t.TempDir()
	C.SetHomeDir(home)
	t.Cleanup(func() { C.SetHomeDir(oldHome) })

	localPath := filepath.Join(home, "clash-config.yaml")
	if err := os.WriteFile(localPath, []byte(yamlText), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := configmanager.New(configmanager.Options{HomeDir: home, DefaultLocalPath: localPath})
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
	previous := configmanager.Current()
	configmanager.SetCurrent(m)
	t.Cleanup(func() { configmanager.SetCurrent(previous) })
	return m
}

func TestControlEndpointExposure(t *testing.T) {
	cases := []struct {
		address  string
		exposed  bool
		loopback bool
	}{
		{"127.0.0.1:9090", false, true},
		{"localhost:9090", false, true},
		{"[::1]:9090", false, true},
		{"0.0.0.0:9090", true, false},
		{":9090", true, false},
		{"[::]:9090", true, false},
		{"192.168.1.5:9090", true, false},
		{"example.com:9090", true, false},
		{"", false, false},
	}
	for _, tc := range cases {
		exposed, loopback := controlEndpointExposure(tc.address)
		if exposed != tc.exposed || loopback != tc.loopback {
			t.Errorf("address %q: got exposed=%v loopback=%v, want %v/%v", tc.address, exposed, loopback, tc.exposed, tc.loopback)
		}
	}
}

func TestAuditEndpointPersistenceAndRedaction(t *testing.T) {
	setupPhase5Manager(t, phase5RouteYAML)
	req := httptest.NewRequest(http.MethodPost, "/config-sources/remote/activate", nil)
	req.RemoteAddr = "127.0.0.1:12345"
	recordAudit(req, "config-source", "config-source.activate", "remote", "https://user:pass@example.com/sub?token=topsecret secret=plain-secret", nil)
	recordAudit(httptest.NewRequest(http.MethodPut, "/service", nil), "service", "service.update", "service.yaml", "secret=another-secret", os.ErrInvalid)

	listReq := httptest.NewRequest(http.MethodGet, "/audit?limit=10", nil)
	rec := httptest.NewRecorder()
	getAuditLog(rec, listReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("audit endpoint status %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	for _, secret := range []string{"user", "pass", "topsecret", "plain-secret", "another-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("audit response leaked %q: %s", secret, body)
		}
	}
	var payload struct {
		Entries   []map[string]any `json:"entries"`
		Total     int              `json:"total"`
		Persisted bool             `json:"persisted"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Total != 2 || len(payload.Entries) != 2 || !payload.Persisted {
		t.Fatalf("unexpected audit payload: %+v", payload)
	}
	if payload.Entries[0]["result"] != "error" || payload.Entries[0]["action"] != "service.update" {
		t.Fatalf("unexpected newest audit entry: %+v", payload.Entries[0])
	}

	auditFile := filepath.Join(configmanager.Current().HomeDir(), "audit.jsonl")
	data, err := os.ReadFile(auditFile)
	if err != nil {
		t.Fatalf("expected persisted audit file: %v", err)
	}
	if strings.Contains(string(data), "topsecret") || strings.Contains(string(data), "another-secret") {
		t.Fatalf("audit file leaked secret: %s", data)
	}

	filterReq := httptest.NewRequest(http.MethodGet, "/audit?result=error&category=service&query=update", nil)
	filterRec := httptest.NewRecorder()
	getAuditLog(filterRec, filterReq)
	if err := json.Unmarshal(filterRec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Total != 1 || len(payload.Entries) != 1 {
		t.Fatalf("unexpected filtered audit payload: %+v", payload)
	}
}

func TestServiceSecretUpdateForcesReauth(t *testing.T) {
	setupPhase5Manager(t, phase5RouteYAML)
	t.Cleanup(func() { setRuntimeSecret("") })
	handler := router(false, "old-secret", "", Cors{})

	updateReq := httptest.NewRequest(http.MethodPut, "/service", strings.NewReader(`{"secret":"new-secret"}`))
	updateReq.Header.Set("Authorization", "Bearer old-secret")
	updateReq.Header.Set("Content-Type", "application/json")
	updateRec := httptest.NewRecorder()
	handler.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("service update status %d: %s", updateRec.Code, updateRec.Body.String())
	}
	var updatePayload map[string]any
	if err := json.Unmarshal(updateRec.Body.Bytes(), &updatePayload); err != nil {
		t.Fatal(err)
	}
	if updatePayload["secret-changed"] != true || updatePayload["secret-applied"] != true || updatePayload["reauth-required"] != true {
		t.Fatalf("unexpected service update response: %+v", updatePayload)
	}

	oldReq := httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	oldReq.Header.Set("Authorization", "Bearer old-secret")
	oldRec := httptest.NewRecorder()
	handler.ServeHTTP(oldRec, oldReq)
	if oldRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old secret to be rejected after change, got %d", oldRec.Code)
	}

	newReq := httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	newReq.Header.Set("Authorization", "Bearer new-secret")
	newRec := httptest.NewRecorder()
	handler.ServeHTTP(newRec, newReq)
	if newRec.Code != http.StatusOK {
		t.Fatalf("expected new secret to be accepted, got %d: %s", newRec.Code, newRec.Body.String())
	}

	entries, _ := currentAuditStore().List(10, audit.Filter{Query: "service.update"})
	if len(entries) == 0 || !strings.Contains(entries[0].Detail, "secret") {
		t.Fatalf("expected service update audit record with modified fields, got %+v", entries)
	}
	if strings.Contains(entries[0].Detail, "new-secret") || strings.Contains(entries[0].Detail, "old-secret") {
		t.Fatalf("service audit detail leaked secret value: %+v", entries[0])
	}
}

func TestExportDiagnosticsRedactsSensitiveData(t *testing.T) {
	m := setupPhase5Manager(t, phase5RouteYAML)
	if err := m.UpdateSource(config.ConfigSource{
		Name:   "remote-test",
		Type:   config.ConfigSourceRemote,
		URL:    "https://alice:pass@example.com/sub?token=token-123",
		Header: map[string]string{"Authorization": "Bearer header-secret"},
	}); err != nil {
		t.Fatalf("UpdateSource: %v", err)
	}
	log.ClearHistoryForTest()
	t.Cleanup(log.ClearHistoryForTest)
	log.Infoln("[Test] fetch https://alice:pass@example.com/sub?token=log-token secret=log-secret")

	req := httptest.NewRequest(http.MethodGet, "/diagnostics/export", nil)
	rec := httptest.NewRecorder()
	exportDiagnostics(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("export status %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "mihomo-diagnostics-") {
		t.Fatalf("unexpected content disposition: %q", rec.Header().Get("Content-Disposition"))
	}
	body := rec.Body.String()
	for _, secret := range []string{"old-secret", "alice", "pass@", "token-123", "header-secret", "log-token", "log-secret"} {
		if strings.Contains(body, secret) {
			t.Fatalf("diagnostics export leaked %q", secret)
		}
	}
	for _, expected := range []string{`"recentLogs"`, `"headerRedacted": true`, `token=***`, `"security"`, `"audit"`} {
		if !strings.Contains(body, expected) {
			t.Fatalf("diagnostics export missing %q", expected)
		}
	}
	entries, _ := currentAuditStore().List(10, audit.Filter{Action: "diagnostics.export"})
	if len(entries) != 1 {
		t.Fatalf("expected diagnostics export audit entry, got %+v", entries)
	}
}

func TestBuildHealthReportSecurityWarnings(t *testing.T) {
	yamlText := `mixed-port: 0
mode: rule
log-level: silent
external-controller: 0.0.0.0:19191
secret: ""
rules:
  - MATCH,DIRECT
`
	setupPhase5Manager(t, yamlText)
	report := buildHealthReport()
	if report.Security.RiskLevel != "error" || !report.Security.Exposed || report.Security.SecretSet {
		t.Fatalf("unexpected security diagnostics: %+v", report.Security)
	}
	found := false
	for _, warning := range report.Warnings {
		if warning.Category == "security" && warning.Severity == "error" && strings.Contains(warning.Title, "对外暴露") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected exposed control plane security error, got warnings: %+v", report.Warnings)
	}
}
