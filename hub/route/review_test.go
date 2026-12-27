package route

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/configmanager"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
)

func resetRuntimeSecretForTest(t *testing.T) {
	t.Helper()
	runtimeSecretHolder = &secretHolder{}
	t.Cleanup(func() {
		runtimeSecretHolder = &secretHolder{}
	})
}

func TestTopStatsCountsConnectionAfterInitialZeroBytes(t *testing.T) {
	meta := &C.Metadata{Host: "example.com"}
	chain := C.Chain{"DIRECT"}
	acc := &topStatsAccumulator{
		domains: map[string]*TopStat{},
		proxies: map[string]*TopStat{},
		prev:    map[string]connBytes{},
		counted: map[string]topStatsAttribution{},
	}
	id := "connection-1"
	acc.aggregate(map[string]topStatsConnection{
		id: {bytes: connBytes{up: 0, down: 0}, meta: meta, chain: chain},
	})
	acc.aggregate(map[string]topStatsConnection{
		id: {bytes: connBytes{up: 100, down: 200}, meta: meta, chain: chain},
	})
	domain := acc.domains["example.com"]
	proxy := acc.proxies["DIRECT"]
	if domain == nil || proxy == nil {
		t.Fatalf("expected domain and proxy stats, got domains=%+v proxies=%+v", acc.domains, acc.proxies)
	}
	if domain.Connections != 1 || domain.Upload != 100 || domain.Download != 200 || domain.Total != 300 {
		t.Fatalf("unexpected domain stats after first traffic: %+v", domain)
	}
	if proxy.Connections != 1 || proxy.Upload != 100 || proxy.Download != 200 || proxy.Total != 300 {
		t.Fatalf("unexpected proxy stats after first traffic: %+v", proxy)
	}
	acc.aggregate(map[string]topStatsConnection{
		id: {bytes: connBytes{up: 300, down: 400}, meta: meta, chain: chain},
	})
	if domain.Connections != 1 || domain.Upload != 300 || domain.Download != 400 || domain.Total != 700 {
		t.Fatalf("connection count should not increment on subsequent samples: %+v", domain)
	}
	if proxy.Connections != 1 || proxy.Upload != 300 || proxy.Download != 400 || proxy.Total != 700 {
		t.Fatalf("unexpected proxy stats after second sample: %+v", proxy)
	}
}

func TestConfigSchemaPartialTunKeepsEnable(t *testing.T) {
	def := LC.Tun{Enable: true, MTU: 9000}
	var schema configSchema
	if err := json.Unmarshal([]byte(`{"tun":{"mtu":1500}}`), &schema); err != nil {
		t.Fatal(err)
	}
	got := pointerOrDefaultTun(schema.Tun, def)
	if !got.Enable || got.MTU != 1500 {
		t.Fatalf("partial TUN patch should preserve enable: %+v", got)
	}
	var schemaWithTuic configSchema
	if err := json.Unmarshal([]byte(`{"tuic-server":{"listen":"127.0.0.1:443"}}`), &schemaWithTuic); err != nil {
		t.Fatal(err)
	}
	tuic := pointerOrDefaultTuicServer(schemaWithTuic.TuicServer, LC.TuicServer{Enable: true, Listen: "0.0.0.0:443"})
	if !tuic.Enable || tuic.Listen != "127.0.0.1:443" {
		t.Fatalf("partial TUIC patch should preserve enable: %+v", tuic)
	}
}

func TestConfigSchemaValidationRejectsInvalidPorts(t *testing.T) {
	port := 70000
	if err := validateGeneralPatch(&configSchema{Port: &port}); err == nil {
		t.Fatal("expected out-of-range port to be rejected")
	}
	badMode := tunnel.TunnelMode(99)
	if err := validateGeneralPatch(&configSchema{Mode: &badMode}); err == nil {
		t.Fatal("expected invalid mode to be rejected")
	}
}

func TestConnectionsRejectsNonPositiveInterval(t *testing.T) {
	for _, query := range []string{"interval=0", "interval=-1", "interval=abc", "interval=9223372036854775807"} {
		req := httptest.NewRequest(http.MethodGet, "/connections?"+query, nil)
		rec := httptest.NewRecorder()
		getConnections(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("query %q: expected 400, got %d", query, rec.Code)
		}
	}
}

func TestDebugProfilerRequiresAuthentication(t *testing.T) {
	resetRuntimeSecretForTest(t)
	oldLevel := log.Level()
	log.SetLevel(log.DEBUG)
	t.Cleanup(func() { log.SetLevel(oldLevel) })
	handler := router(true, "debug-secret", "", Cors{})

	req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated debug profiler, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
	req.Header.Set("Authorization", "Bearer debug-secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for authenticated debug profiler, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestServiceUpdateRejectsInvalidControlAddress(t *testing.T) {
	m := setupPhase5Manager(t, phase5RouteYAML)
	resetRuntimeSecretForTest(t)
	handler := router(false, "old-secret", "", Cors{})

	req := httptest.NewRequest(http.MethodPut, "/service", strings.NewReader(`{"external-controller":"not-an-address"}`))
	req.Header.Set("Authorization", "Bearer old-secret")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid control address, got %d: %s", rec.Code, rec.Body.String())
	}
	if m.Service().ExternalController != "127.0.0.1:19190" {
		t.Fatalf("invalid address was persisted: %q", m.Service().ExternalController)
	}
}

func TestServiceSecretCanBeClearedAndReEnabledWithoutRestart(t *testing.T) {
	m := setupPhase5Manager(t, phase5RouteYAML)
	resetRuntimeSecretForTest(t)
	handler := router(false, "old-secret", "", Cors{})

	putSecret := func(secret string, auth string) map[string]any {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/service", strings.NewReader(`{"secret":"`+secret+`"}`))
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("update secret %q status %d: %s", secret, rec.Code, rec.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		return payload
	}

	cleared := putSecret("", "old-secret")
	if cleared["secret-changed"] != true || cleared["secret-applied"] != true || cleared["reauth-required"] != false {
		t.Fatalf("unexpected clear-secret response: %+v", cleared)
	}
	if m.Service().Secret != "" {
		t.Fatal("secret was not persisted as empty")
	}
	// Authentication middleware should now allow requests without a token.
	req := httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected open control plane after clearing secret, got %d", rec.Code)
	}

	reenabled := putSecret("newer-secret", "")
	if reenabled["secret-changed"] != true || reenabled["secret-applied"] != true || reenabled["reauth-required"] != true {
		t.Fatalf("unexpected re-enable response: %+v", reenabled)
	}
	// The previously installed middleware must enforce the new secret immediately.
	req = httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without new secret, got %d", rec.Code)
	}
	req = httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	req.Header.Set("Authorization", "Bearer newer-secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with new secret, got %d", rec.Code)
	}
}

func TestBackupRestoreServiceConfigHotSwitchesSecret(t *testing.T) {
	m := setupPhase5Manager(t, phase5RouteYAML)
	resetRuntimeSecretForTest(t)
	handler := router(false, "old-secret", "", Cors{})

	created, err := m.CreateLocalBackups("manual")
	if err != nil {
		t.Fatalf("CreateLocalBackups: %v", err)
	}
	serviceBackupID := ""
	for _, meta := range created {
		if meta.Kind == configmanager.BackupKindServiceConfig {
			serviceBackupID = meta.ID
			break
		}
	}
	if serviceBackupID == "" {
		t.Fatalf("service backup not found in %+v", created)
	}

	updateReq := httptest.NewRequest(http.MethodPut, "/service", strings.NewReader(`{"secret":"middle-secret"}`))
	updateReq.Header.Set("Authorization", "Bearer old-secret")
	updateReq.Header.Set("Content-Type", "application/json")
	updateRec := httptest.NewRecorder()
	handler.ServeHTTP(updateRec, updateReq)
	if updateRec.Code != http.StatusOK {
		t.Fatalf("secret update failed: %d %s", updateRec.Code, updateRec.Body.String())
	}

	restoreReq := httptest.NewRequest(http.MethodPost, "/backups/"+serviceBackupID+"/restore", nil)
	restoreReq.Header.Set("Authorization", "Bearer middle-secret")
	restoreRec := httptest.NewRecorder()
	handler.ServeHTTP(restoreRec, restoreReq)
	if restoreRec.Code != http.StatusOK {
		t.Fatalf("backup restore failed: %d %s", restoreRec.Code, restoreRec.Body.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(restoreRec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload["secret-changed"] != true || payload["secret-applied"] != true ||
		payload["reauth-required"] != true || payload["restart-required"] != true {
		t.Fatalf("unexpected restore flags: %+v", payload)
	}
	if m.Service().Secret != "old-secret" {
		t.Fatalf("service backup did not restore old secret: %q", m.Service().Secret)
	}

	oldReq := httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	oldReq.Header.Set("Authorization", "Bearer middle-secret")
	oldRec := httptest.NewRecorder()
	handler.ServeHTTP(oldRec, oldReq)
	if oldRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected restored old secret to invalidate current secret, got %d", oldRec.Code)
	}
	restoredReq := httptest.NewRequest(http.MethodGet, "/configs/proxy", nil)
	restoredReq.Header.Set("Authorization", "Bearer old-secret")
	restoredRec := httptest.NewRecorder()
	handler.ServeHTTP(restoredRec, restoredReq)
	if restoredRec.Code != http.StatusOK {
		t.Fatalf("expected restored secret accepted, got %d: %s", restoredRec.Code, restoredRec.Body.String())
	}
}

func TestConfigSchemaTunDisableICMPForwarding(t *testing.T) {
	var schema configSchema
	if err := json.Unmarshal([]byte(`{"tun":{"enable":false,"disable-icmp-forwarding":true}}`), &schema); err != nil {
		t.Fatal(err)
	}
	if schema.Tun == nil || schema.Tun.DisableICMPForwarding == nil || !*schema.Tun.DisableICMPForwarding {
		t.Fatalf("disable-icmp-forwarding was not decoded: %+v", schema.Tun)
	}
	tun := pointerOrDefaultTun(schema.Tun, LC.Tun{})
	if !tun.DisableICMPForwarding {
		t.Fatal("disable-icmp-forwarding was not applied to the effective TUN config")
	}
	raw := config.RawTunFromEffective(tun)
	if !raw.DisableICMPForwarding {
		t.Fatal("disable-icmp-forwarding was not persisted from the effective TUN config")
	}
}

func TestDesktopManagedRestartRejected(t *testing.T) {
	t.Setenv("MIHOMO_DESKTOP_PARENT_PID", "12345")
	req := httptest.NewRequest(http.MethodPost, "/restart", nil)
	rec := httptest.NewRecorder()
	restart(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for desktop-managed restart, got %d: %s", rec.Code, rec.Body.String())
	}
}
