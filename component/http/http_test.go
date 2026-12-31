package http

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/listener/inner"
	"github.com/metacubex/mihomo/tunnel"
)

type closeTunnel struct {
	calls atomic.Int32
}

func (t *closeTunnel) HandleTCPConn(conn net.Conn, _ *C.Metadata) {
	t.calls.Add(1)
	_ = conn.Close()
}

func (t *closeTunnel) HandleUDPPacket(C.UDPPacket, *C.Metadata) {}

func (t *closeTunnel) NatTable() C.NatTable { return nil }

func TestHttpRequestSkipsInnerTunnelWhileSuspended(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "ok")
	}))
	defer server.Close()

	fake := &closeTunnel{}
	inner.New(fake)
	t.Cleanup(func() { inner.New(nil) })
	tunnel.OnSuspend()

	resp, err := HttpRequest(context.Background(), server.URL, http.MethodGet, nil, nil)
	if err != nil {
		t.Fatalf("HttpRequest failed while tunnel suspended: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read response body: %v", err)
	}
	if string(body) != "ok" {
		t.Fatalf("unexpected body %q", string(body))
	}
	if calls := fake.calls.Load(); calls != 0 {
		t.Fatalf("expected suspended tunnel to be skipped, got %d inner calls", calls)
	}
}
