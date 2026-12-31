package route

import (
	"context"
	"fmt"
	"net"
	"net/http"
	ns "net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/http/httptest"
	"github.com/metacubex/mihomo/component/geodata"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
	lr "github.com/sirupsen/logrus"
)

func setupRuntimeConfig(t *testing.T, p int) *configmanager.Manager {
	data := fmt.Sprintf("port: %d\nmode: rule\nlog-level: info\nrules: ['MATCH,DIRECT']\n", p)
	m := setupPhase5Manager(t, data)
	if err := m.UpdateServiceOverrides(func(s *config.ServiceConfig) { s.ResetOverride("mode"); s.ProxyEnabled = true }); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseWithService([]byte(data), m.Service())
	if err != nil {
		t.Fatal(err)
	}
	executor.SetProxyEnabledInitial(true)
	executor.ApplyConfig(cfg, true)
	t.Cleanup(func() { executor.SetProxyEnabled(false) })
	return m
}

func patchRuntimeConfig(data string) int {
	r := httptest.NewRequest("PATCH", "/configs", strings.NewReader(data))
	w := httptest.NewRecorder()
	patchConfigs(w, r)
	return w.Code
}

func TestBusyPortPatchRollsBack(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	old := free.Addr().(*net.TCPAddr).Port
	free.Close()
	busy := l.Addr().(*net.TCPAddr).Port
	m := setupRuntimeConfig(t, old)
	before := executor.GetProxyStatus()
	code := patchRuntimeConfig(fmt.Sprintf("{\"port\":%d,\"mode\":\"direct\"}", busy))
	first := executor.GetProxyStatus()
	shown := executor.GetGeneral().Port
	disk, err := config.LoadServiceConfig(m.ServicePath())
	if err != nil {
		t.Fatal(err)
	}
	if tunnel.Mode().String() != "rule" || disk.Mode != nil {
		t.Fatal("the rejected port patch changed the mode")
	}
	if before.Status != "ok" || code < 400 || first.Status != "ok" || shown != old || m.EffectiveRaw().Port != old || (disk.Port != nil && *disk.Port != old) {
		t.Fatalf("failed patch: status %d, before=%+v after=%+v desired=%d effective=%d disk=%v", code, before, first, shown, m.EffectiveRaw().Port, disk.Port)
	}
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", old), time.Second)
	if err != nil {
		t.Fatalf("original listener was lost: %v", err)
	}
	conn.Close()
}

type validationHook struct {
	once             sync.Once
	entered, release chan struct{}
}

func (h *validationHook) Levels() []lr.Level { return lr.AllLevels }

func (h *validationHook) Fire(e *lr.Entry) error {
	if strings.Contains(e.Message, "Geodata Loader mode:") {
		h.once.Do(func() { close(h.entered); <-h.release })
	}
	return nil
}

func TestValidationPreservesConcurrentPatch(t *testing.T) {
	m := setupRuntimeConfig(t, 0)
	log.SetLevel(log.INFO)
	h := &validationHook{entered: make(chan struct{}), release: make(chan struct{})}
	logger := lr.StandardLogger()
	hooks := logger.ReplaceHooks(make(lr.LevelHooks))
	defer logger.ReplaceHooks(hooks)
	logger.AddHook(h)
	original := geodata.CurrentOptions()
	result := make(chan int, 1)
	before := tunnel.Mode().String()
	go func() {
		r := httptest.NewRequest("POST", "/configs/validate", strings.NewReader("{\"payload\":\"mode: direct\\ngeodata-loader: standard\\ngeosite-matcher: mph\\nrules: ['MATCH,DIRECT']\\n\"}"))
		w := httptest.NewRecorder()
		validateConfigs(w, r)
		result <- w.Code
	}()
	select {
	case <-h.entered:
	case <-time.After(3 * time.Second):
		close(h.release)
		t.Fatal("no validation hook")
	}
	duringOptions := geodata.CurrentOptions()
	during := tunnel.Mode().String()
	patch := patchRuntimeConfig("{\"mode\":\"global\"}")
	afterPatch := tunnel.Mode().String()
	close(h.release)
	validate := <-result
	disk, err := config.LoadServiceConfig(m.ServicePath())
	if err != nil {
		t.Fatal(err)
	}
	if validate != 200 || patch != 204 || before != "rule" || during != before || duringOptions != original || afterPatch != "global" || tunnel.Mode().String() != afterPatch || disk.Mode == nil || disk.Mode.String() != afterPatch || m.EffectiveRaw().Mode.String() != afterPatch {
		t.Fatalf("validate=%d patch=%d mode=%s -> %s -> %s -> %s disk=%v effective=%v", validate, patch, before, during, afterPatch, tunnel.Mode(), disk.Mode, m.EffectiveRaw().Mode)
	}
}

func TestCreateSourceConflictAndPendingEdit(t *testing.T) {
	m := setupPhase5Manager(t, "rules: ['MATCH,DIRECT']\n")
	if err := os.WriteFile(filepath.Join(m.HomeDir(), "next.yaml"), []byte("rules: ['MATCH,REJECT']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	put := func(query string) int {
		req := httptest.NewRequest("PUT", "/local"+query, strings.NewReader("{\"name\":\"local\",\"type\":\"local\",\"path\":\"next.yaml\"}"))
		rec := httptest.NewRecorder()
		configSourceRouter().ServeHTTP(rec, req)
		return rec.Code
	}
	before := m.SourcesStatus()[0]
	for _, query := range []string{"?create=true", "?create=true&activate=true"} {
		if code := put(query); code != 409 || m.SourcesStatus()[0].Path != before.Path || m.SourcesStatus()[0].Pending {
			t.Fatalf("duplicate %s: %d %+v", query, code, m.SourcesStatus())
		}
	}
	if code := put(""); code != 200 || !m.SourcesStatus()[0].Pending || m.EffectiveRaw().Rule[0] != "MATCH,DIRECT" {
		t.Fatalf("save-only edit: %d %+v", code, m.SourcesStatus())
	}
	if err := m.ApplyActive(context.Background()); err != nil {
		t.Fatal(err)
	}
	if status := m.SourcesStatus()[0]; status.Pending || status.Temporary || m.EffectiveRaw().Rule[0] != "MATCH,REJECT" {
		t.Fatalf("applied: %+v", status)
	}
	m.SetTemporaryConfig([]byte("rules: ['MATCH,DIRECT']\n"))
	if !m.SourcesStatus()[0].Temporary {
		t.Fatal("missing temporary state")
	}
	if err := m.ApplyActive(context.Background()); err != nil || m.SourcesStatus()[0].Temporary {
		t.Fatalf("reload: %v %+v", err, m.SourcesStatus())
	}
}

func TestPatchMovesSocksPortToHTTP(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p := l.Addr().(*net.TCPAddr).Port
	l.Close()
	data := fmt.Sprintf("socks-port: %d\nrules: ['MATCH,DIRECT']\n", p)
	m := setupPhase5Manager(t, data)
	cfg, err := config.ParseWithService([]byte(data), m.Service())
	if err != nil {
		t.Fatal(err)
	}
	executor.SetProxyEnabledInitial(true)
	executor.ApplyConfig(cfg, true)
	defer executor.SetProxyEnabled(false)
	before := executor.GetProxyStatus()
	patch := fmt.Sprintf("{\"socks-port\":0,\"port\":%d}", p)
	rec := httptest.NewRecorder()
	patchConfigs(rec, httptest.NewRequest("PATCH", "/configs", strings.NewReader(patch)))
	after := executor.GetProxyStatus()
	if rec.Code != 204 || before.Status != "ok" || after.Status != "ok" || executor.GetGeneral().Port != p || executor.GetGeneral().SocksPort != 0 {
		t.Fatalf("move port %d: %d before=%+v after=%+v", p, rec.Code, before, after)
	}
}

func TestRuleDisableDuringAutoRefresh(t *testing.T) {
	m := setupPhase5Manager(t, "rules: ['MATCH,DIRECT']\n")
	ctx := context.Background()
	m.SetApplier(func(data []byte, s *config.ServiceConfig) error {
		c, err := config.ParseWithService(data, s)
		if err != nil {
			return err
		}
		executor.ApplyConfig(c, true)
		return nil
	})
	executor.SetProxyEnabledInitial(true)
	defer executor.SetProxyEnabled(false)
	var count atomic.Int32
	waiting, resume := make(chan struct{}), make(chan struct{})
	server := ns.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if count.Add(1) == 1 {
			fmt.Fprint(w, "rules: ['DOMAIN,example.test,REJECT','MATCH,DIRECT']\n")
			return
		}
		if count.Load() == 2 {
			close(waiting)
			<-resume
		}
		fmt.Fprint(w, "rules: ['DOMAIN,example.test,REJECT','DOMAIN,other.test,DIRECT','MATCH,DIRECT']\n")
	}))
	defer server.Close()
	if err := m.SaveAndActivateSource(ctx, config.ConfigSource{Type: "remote", Name: "demo", URL: server.URL}, ""); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- m.RefreshSource(ctx, "demo") }()
	select {
	case <-waiting:
	case err := <-done:
		t.Fatalf("refresh finished early: %v", err)
	case <-time.After(5 * time.Second):
		close(resume)
		t.Fatal("refresh did not start")
	}
	req := httptest.NewRequest("PATCH", "/rules/disable", strings.NewReader("{\"0\":true}"))
	rec := httptest.NewRecorder()
	disableRules(rec, req)
	disabled := func() bool { return tunnel.Rules()[0].(C.RuleWrapper).IsDisabled() }
	first := disabled()
	close(resume)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	after := disabled()
	if err := m.RefreshSource(ctx, "demo"); err != nil {
		t.Fatal(err)
	}
	disk, err := config.LoadServiceConfig(m.ServicePath())
	if err != nil {
		t.Fatal(err)
	}
	if rec.Code != 204 || !first || !after || !disabled() || len(disk.DisabledRules) != 1 || len(tunnel.Rules()) != 3 {
		t.Fatalf("patch=%d first=%t refreshed=%t repeated=%t persisted=%v rules=%d", rec.Code, first, after, disabled(), disk.DisabledRules, len(tunnel.Rules()))
	}
}
