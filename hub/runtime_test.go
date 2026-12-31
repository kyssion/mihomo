package hub

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

func TestFullApplyRollsBackBusyPort(t *testing.T) {
	home := t.TempDir()
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(home)
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	old, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := old.Addr().(*net.TCPAddr).Port
	old.Close()
	path := filepath.Join(home, "clash-config.yaml")
	data := []byte(fmt.Sprintf("port: %d\nlog-level: silent\nrules: ['MATCH,DIRECT']\n", addr))
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := configmanager.New(configmanager.Options{HomeDir: home, DefaultLocalPath: path, Applier: func(data []byte, svc *config.ServiceConfig) error { return ApplyRuntimeWithService(data, svc) }})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Stop()
	executor.SetProxyEnabledInitial(false)
	defer executor.SetProxyEnabled(false)
	if err = m.ApplyActive(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err = m.SetProxyEnabled(true); err != nil {
		t.Fatal(err)
	}
	if listener.GetPorts().Port != addr {
		t.Fatal("initial setup failed")
	}
	p := busy.Addr().(*net.TCPAddr).Port
	err = m.EditService(context.Background(), true, func(svc *config.ServiceConfig) error { svc.Port = &p; return nil })
	disk, e := config.LoadServiceConfig(m.ServicePath())
	if e != nil {
		t.Fatal(e)
	}
	if disk.Port == nil {
		t.Fatal("previous port missing from disk")
	}
	if err == nil || listener.GetPorts().Port != addr || *disk.Port != addr {
		t.Fatalf("previous=%d occupied=%d persisted=%d runtime=%d error=%v state=%+v", addr, p, *disk.Port, listener.GetPorts().Port, err, executor.GetProxyStatus())
	}
}

type delayedProxy struct {
	C.Proxy
	entered, release chan struct{}
	out              net.Conn
}

func (p *delayedProxy) DialContext(ctx context.Context, m *C.Metadata) (C.Conn, error) {
	close(p.entered)
	// Deliberately mimic a dialer that cannot abort an in-flight connect.
	<-p.release
	return outbound.NewConn(p.out, p), nil
}

func TestPauseRejectsLateDial(t *testing.T) {
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(t.TempDir())
	executor.SetProxyEnabledInitial(true)
	defer executor.SetProxyEnabled(false)
	cfg, err := config.Parse([]byte("port: 0\nlog-level: silent\nrules: ['MATCH,DIRECT']\n"))
	if err != nil {
		t.Fatal(err)
	}
	in, client := net.Pipe()
	defer client.Close()
	defer in.Close()
	out, server := net.Pipe()
	defer server.Close()
	defer out.Close()
	p := &delayedProxy{adapter.NewProxy(outbound.NewDirect()), make(chan struct{}), make(chan struct{}), out}
	cfg.Proxies["DIRECT"] = p
	if err := executor.ApplyConfig(cfg, true); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		tunnel.Tunnel.HandleTCPConn(in, &C.Metadata{NetWork: C.TCP, Type: C.HTTP, Host: "example.test", DstPort: 80})
	}()
	select {
	case <-p.entered:
	case <-time.After(time.Second):
		t.Fatal("dial not reached")
	}
	if err = executor.SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	close(p.release)
	server.SetReadDeadline(time.Now().Add(time.Second))
	go client.Write([]byte("A"))
	buf := make([]byte, 1)
	n, _ := server.Read(buf)
	active := len(statistic.DefaultManager.Snapshot().Connections)
	client.Close()
	server.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("relay did not exit")
	}
	if n > 0 || active != 0 {
		t.Errorf("paused=%v live=%d transferred=%q", executor.ProxyPaused(), active, buf)
	}
}

type delayedUDPProxy struct {
	C.Proxy
	entered, release chan struct{}
	pc               net.PacketConn
}

func (p *delayedUDPProxy) ListenPacketContext(context.Context, *C.Metadata) (C.PacketConn, error) {
	close(p.entered)
	<-p.release
	return outbound.NewPacketConn(p.pc, outbound.NewDirect()), nil
}

type queuedDatagram struct {
	C.UDPPacket
	addr    net.Addr
	dropped chan struct{}
}

func (p *queuedDatagram) LocalAddr() net.Addr { return p.addr }
func (p *queuedDatagram) Data() []byte        { return []byte("stale") }
func (p *queuedDatagram) Drop()               { close(p.dropped) }

func TestPauseResumeRejectsLateUDP(t *testing.T) {
	defer C.SetHomeDir(C.Path.HomeDir())
	C.SetHomeDir(t.TempDir())
	executor.SetProxyEnabledInitial(true)
	defer executor.SetProxyEnabled(false)
	cfg, err := config.Parse([]byte("log-level: silent\nrules: ['MATCH,DIRECT']\n"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	proxy := &delayedUDPProxy{adapter.NewProxy(outbound.NewDirect()), make(chan struct{}), make(chan struct{}), conn}
	cfg.Proxies["DIRECT"] = proxy
	if err := executor.ApplyConfig(cfg, true); err != nil {
		t.Fatal(err)
	}
	packet := &queuedDatagram{addr: conn.LocalAddr(), dropped: make(chan struct{})}
	tunnel.Tunnel.HandleUDPPacket(packet, &C.Metadata{NetWork: C.UDP, Type: C.SOCKS5, DstIP: netip.MustParseAddr("127.0.0.1"), DstPort: uint16(conn.LocalAddr().(*net.UDPAddr).Port)})
	select {
	case <-proxy.entered:
	case <-time.After(time.Second):
		t.Fatal("UDP dial not reached")
	}
	if err := executor.SetProxyEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := executor.SetProxyEnabled(true); err != nil {
		t.Fatal(err)
	}
	close(proxy.release)
	select {
	case <-packet.dropped:
	case <-time.After(2 * time.Second):
		t.Fatal("queued datagram leaked")
	}
	if conn.SetReadDeadline(time.Now()) == nil || len(statistic.DefaultManager.Snapshot().Connections) != 0 {
		t.Fatal("stale UDP association survived resume")
	}
}
