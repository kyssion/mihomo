package geodata

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/listener/inner"
	"github.com/metacubex/mihomo/tunnel"
)

type failTunnel struct {
	calls atomic.Int32
}

func (t *failTunnel) HandleTCPConn(conn net.Conn, _ *C.Metadata) {
	t.calls.Add(1)
	_ = conn.Close()
}

func (t *failTunnel) HandleUDPPacket(C.UDPPacket, *C.Metadata) {}

func (t *failTunnel) NatTable() C.NatTable { return nil }

func TestDownloadToPathWithWritesAtomicallyAndRejectsHTTPError(t *testing.T) {
	payload := []byte("fresh-database")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fail" {
			http.Error(w, "nope", http.StatusBadGateway)
			return
		}
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	dir := t.TempDir()
	target := filepath.Join(dir, "geoip.metadb")
	if err := os.WriteFile(target, []byte("old-database"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := CurrentOptions().downloadToPathWith(context.Background(), server.URL+"/fail", target); err == nil {
		t.Fatal("expected HTTP error status to fail")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old-database" {
		t.Fatalf("failed download must keep old file, got %q", string(got))
	}

	if err := CurrentOptions().downloadToPathWith(context.Background(), server.URL+"/ok", target); err != nil {
		t.Fatalf("download failed: %v", err)
	}
	got, err = os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("unexpected downloaded content %q", string(got))
	}
	matches, err := filepath.Glob(filepath.Join(dir, ".*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 0 {
		t.Fatalf("temporary files left behind: %v", matches)
	}
}

func TestDownloadToPathFallsBackToDirectWhenTunnelFails(t *testing.T) {
	payload := []byte("db")
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = io.WriteString(w, string(payload))
	}))
	defer server.Close()

	fake := &failTunnel{}
	inner.New(fake)
	t.Cleanup(func() { inner.New(nil) })
	tunnel.OnRunning()
	t.Cleanup(tunnel.OnSuspend)

	target := filepath.Join(t.TempDir(), "geoip.metadb")
	if err := CurrentOptions().downloadToPath(server.URL, target); err != nil {
		t.Fatalf("expected direct fallback to succeed: %v", err)
	}
	if fake.calls.Load() == 0 {
		t.Fatal("expected first attempt to use the active tunnel")
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("unexpected downloaded content %q", string(got))
	}
	if hits.Load() != 1 {
		t.Fatalf("expected one direct request, got %d", hits.Load())
	}
}
