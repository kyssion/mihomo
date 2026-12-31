package dns

import (
	"context"
	"net"
	"sync"

	"github.com/metacubex/mihomo/common/sockopt"
	"github.com/metacubex/mihomo/component/resolver"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"

	D "github.com/miekg/dns"
)

var (
	serverMu sync.Mutex
	address  string
	server   = &Server{}

	dnsDefaultTTL uint32 = 600
)

type Server struct {
	serviceMu sync.RWMutex
	service   resolver.Service
	tcpServer *transportServer
	udpServer *transportServer
}

type serverHandler struct {
	*Server
	isUDP bool
}

// ServeDNS implement D.Handler ServeDNS
func (s serverHandler) ServeDNS(w D.ResponseWriter, r *D.Msg) {
	s.serviceMu.RLock()
	service := s.service
	s.serviceMu.RUnlock()
	msg, err := service.ServeMsg(context.Background(), r)
	if err != nil {
		m := new(D.Msg)
		m.SetRcode(r, D.RcodeServerFailure)
		// does not matter if this write fails
		w.WriteMsg(m)
		return
	}
	if s.isUDP {
		// RFC 6891: fit the reply into the client's advertised buffer size,
		// setting the TC bit if records must be dropped; 512 when no OPT present
		msg.Truncate(resolver.RequestUDPSize(r))
	}
	msg.Compress = true
	w.WriteMsg(msg)
}

func (s *Server) UDPHandler() D.Handler {
	return serverHandler{Server: s, isUDP: true}
}

func (s *Server) TCPHandler() D.Handler {
	return serverHandler{Server: s, isUDP: false}
}

func (s *Server) SetService(service resolver.Service) {
	s.serviceMu.Lock()
	s.service = service
	s.serviceMu.Unlock()
}

type transportServer struct {
	*D.Server
	done chan struct{}
}

func (s *transportServer) running() bool {
	if s == nil {
		return false
	}
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

// Shutdown can only stop an activated server. Wait for the library's startup
// notification or an early error before publishing the listener.
func startServer(s *D.Server) *transportServer {
	ready := make(chan struct{})
	s.NotifyStartedFunc = func() { close(ready) }
	running := &transportServer{Server: s, done: make(chan struct{})}
	go func() {
		defer close(running.done)
		if err := s.ActivateAndServe(); err != nil {
			log.Errorln("DNS server %s stopped: %s", s.Addr, err)
		}
		if s.PacketConn != nil {
			_ = s.PacketConn.Close()
		}
		if s.Listener != nil {
			_ = s.Listener.Close()
		}
	}()
	select {
	case <-ready:
		return running
	case <-running.done:
		return nil
	}
}

func (s *transportServer) stop() {
	if s != nil {
		if s.running() {
			_ = s.Shutdown()
		}
		<-s.done
	}
}

// ListenerStatus reports actual bindings for the requested DNS endpoint.
func ListenerStatus(addr string) (tcp, udp bool) {
	serverMu.Lock()
	defer serverMu.Unlock()
	if address != addr {
		return false, false
	}
	return server.tcpServer.running(), server.udpServer.running()
}

func ReCreateServer(addr string, lc C.InboundListenConfig, service resolver.Service) {
	serverMu.Lock()
	defer serverMu.Unlock()

	if addr != address || lc == nil || service == nil {
		server.tcpServer.stop()
		server.udpServer.stop()
		server = &Server{}
		address = ""
	}
	if addr == "" || lc == nil || service == nil {
		return
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" || port == "0" {
		if err != nil {
			log.Errorln("Start DNS server error: %s", err)
		}
		return
	}
	address = addr
	server.SetService(service)
	if !server.udpServer.running() {
		p, err := lc.ListenPacket(context.Background(), "udp", addr)
		if err != nil {
			log.Errorln("Start DNS server(UDP) error: %s", err)
		} else {
			if err := sockopt.UDPReuseaddr(p); err != nil {
				log.Warnln("Failed to Reuse UDP Address: %s", err)
			}
			server.udpServer = startServer(&D.Server{Addr: addr, PacketConn: p, Handler: server.UDPHandler()})
			if server.udpServer != nil {
				log.Infoln("DNS server(UDP) listening at: %s", p.LocalAddr())
			}
		}
	}
	if !server.tcpServer.running() {
		l, err := lc.Listen(context.Background(), "tcp", addr)
		if err != nil {
			log.Errorln("Start DNS server(TCP) error: %s", err)
		} else {
			server.tcpServer = startServer(&D.Server{Addr: addr, Listener: l, Handler: server.TCPHandler()})
			if server.tcpServer != nil {
				log.Infoln("DNS server(TCP) listening at: %s", l.Addr())
			}
		}
	}
}
