package configsource

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/config"
)

func TestFetchRemoteAndCache(t *testing.T) {
	body := "mixed-port: 0\nproxies: []\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=3")
		_, _ = w.Write([]byte(body))
	}))
	defer server.Close()

	home := t.TempDir()
	src := config.ConfigSource{
		Name:     "test-sub",
		Type:     config.ConfigSourceRemote,
		URL:      server.URL + "/sub?token=secret-token",
		Timeout:  5,
		Interval: 60,
	}
	res, err := FetchRemote(context.Background(), home, src)
	if err != nil {
		t.Fatalf("FetchRemote: %v", err)
	}
	if !res.Changed || string(res.Data) != body {
		t.Fatalf("unexpected fetch result: changed=%v data=%q", res.Changed, res.Data)
	}
	if res.Meta.ETag != `"v1"` || res.Meta.SubscriptionUserInfo == "" || res.Meta.Size != len(body) {
		t.Fatalf("unexpected meta: %+v", res.Meta)
	}
	if err := WriteRemoteCache(home, src.Name, res.Data, res.Meta); err != nil {
		t.Fatalf("WriteRemoteCache: %v", err)
	}
	data, meta, err := ReadRemoteCache(home, src.Name)
	if err != nil {
		t.Fatalf("ReadRemoteCache: %v", err)
	}
	if string(data) != body || meta.SHA256 == "" || meta.Name != src.Name {
		t.Fatalf("unexpected cache: %+v %q", meta, data)
	}
	info, err := os.Stat(SnapshotPath(home, src.Name))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 snapshot permission, got %o", info.Mode().Perm())
	}
	if err := DeleteRemoteCache(home, src.Name); err != nil {
		t.Fatalf("DeleteRemoteCache: %v", err)
	}
	if _, err := os.Stat(SnapshotPath(home, src.Name)); !os.IsNotExist(err) {
		t.Fatalf("expected snapshot to be removed, got %v", err)
	}
}

func TestFetchRemoteErrorsAreSanitizedAndLimited(t *testing.T) {
	secretURL := "http://127.0.0.1:1/sub?token=super-secret-token"
	home := t.TempDir()
	src := config.ConfigSource{Name: "offline", Type: config.ConfigSourceRemote, URL: secretURL, Timeout: 2}
	_, err := FetchRemote(context.Background(), home, src)
	if err == nil {
		t.Fatal("expected connection error")
	}
	if strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("URL token leaked in error: %v", err)
	}
	if !strings.Contains(err.Error(), "***") {
		t.Fatalf("expected masked query in error, got: %v", err)
	}

	big := strings.Repeat("a", 2048)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(big))
	}))
	defer server.Close()
	src2 := config.ConfigSource{Name: "big", Type: config.ConfigSourceRemote, URL: server.URL, SizeLimit: 100, Timeout: 2}
	if _, err := FetchRemote(context.Background(), home, src2); err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
		t.Fatalf("expected size limit error, got %v", err)
	}
}

func TestSafeNameWindowsReservedNames(t *testing.T) {
	for _, name := range []string{"CON", "con", "NUL", "NUL.", "COM1", "lpt9", "PRN", "AUX"} {
		got := SafeName(name)
		if isWindowsReservedName(got) {
			t.Fatalf("SafeName(%q) = %q is still a Windows reserved name", name, got)
		}
		if strings.ContainsAny(got, `/\\:*?"<>|`) {
			t.Fatalf("SafeName(%q) = %q contains invalid Windows path characters", name, got)
		}
	}
	safe := SafeName("normal-name_1")
	if isWindowsReservedName(safe) || !strings.HasPrefix(safe, "normal-name_1-") {
		t.Fatalf("unexpected SafeName result: %q", safe)
	}
}

func TestMaskURLAndLocalRead(t *testing.T) {
	masked := MaskURL("https://user:pass@example.com/sub?token=abc")
	if strings.Contains(masked, "token=abc") || strings.Contains(masked, "pass") {
		t.Fatalf("URL not masked: %s", masked)
	}
	home := t.TempDir()
	p := filepath.Join(home, "local.yaml")
	if err := os.WriteFile(p, []byte("mixed-port: 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := ReadLocal(home, config.ConfigSource{Name: "local", Type: config.ConfigSourceLocal, Path: "local.yaml"})
	if err != nil || string(data) != "mixed-port: 0\n" {
		t.Fatalf("ReadLocal: %v %q", err, data)
	}
}
