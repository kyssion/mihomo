package main

import (
	"fmt"
	"net"
	"testing"

	"github.com/miekg/dns"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func exchange(address, domain string, tp uint16) ([]dns.RR, error) {
	client := dns.Client{}
	query := &dns.Msg{}
	query.SetQuestion(dns.Fqdn(domain), tp)

	r, _, err := client.Exchange(query, address)
	if err != nil {
		return nil, err
	}
	return r.Answer, nil
}

// Keep forwarding and fake-IP filter checks independent of public DNS.
func startDNSUpstream(t *testing.T) string {
	t.Helper()
	conn, err := net.ListenPacket("udp4", "127.0.0.1:0")
	require.NoError(t, err)
	srv := &dns.Server{PacketConn: conn, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, req *dns.Msg) {
		resp := new(dns.Msg).SetReply(req)
		q := req.Question[0]
		hdr := dns.RR_Header{Name: q.Name, Rrtype: q.Qtype, Class: dns.ClassINET}
		switch {
		case q.Name == "1.1.1.1.nip.io." && q.Qtype == dns.TypeA:
			resp.Answer = []dns.RR{&dns.A{Hdr: hdr, A: net.IPv4(1, 1, 1, 1)}}
		case q.Name == "2606-4700-4700--1111.sslip.io." && q.Qtype == dns.TypeAAAA:
			resp.Answer = []dns.RR{&dns.AAAA{Hdr: hdr, AAAA: net.ParseIP("2606:4700:4700::1111")}}
		default:
			resp.Rcode = dns.RcodeNameError
		}
		assert.NoError(t, w.WriteMsg(resp))
	})}
	done := make(chan error, 1)
	go func() { done <- srv.ActivateAndServe() }()
	t.Cleanup(func() {
		if err := srv.Shutdown(); err != nil {
			_ = conn.Close()
			t.Error(err)
		}
		assert.NoError(t, <-done)
	})
	return conn.LocalAddr().String()
}

func TestMihomo_DNS(t *testing.T) {
	basic := `
log-level: silent
dns:
  enable: true
  listen: 127.0.0.1:8553
  nameserver:
    - %s
`

	err := parseAndApply(fmt.Sprintf(basic, startDNSUpstream(t)))
	require.NoError(t, err)
	defer cleanup(t)

	rr, err := exchange("127.0.0.1:8553", "1.1.1.1.nip.io", dns.TypeA)
	require.NoError(t, err)
	require.NotEmpty(t, rr)
	require.IsType(t, &dns.A{}, rr[0])
	record := rr[0].(*dns.A)
	assert.Equal(t, "1.1.1.1", record.A.String())

	rr, err = exchange("127.0.0.1:8553", "2606-4700-4700--1111.sslip.io", dns.TypeAAAA)
	require.NoError(t, err)
	assert.Empty(t, rr)
}

func TestMihomo_DNSHostAndFakeIP(t *testing.T) {
	basic := `
log-level: silent
hosts:
  foo.mihomo.dev: 1.1.1.1
dns:
  enable: true
  listen: 127.0.0.1:8553
  ipv6: true
  enhanced-mode: fake-ip
  fake-ip-range: 198.18.0.1/16
  fake-ip-filter:
    - .sslip.io
  nameserver:
    - %s
`

	err := parseAndApply(fmt.Sprintf(basic, startDNSUpstream(t)))
	require.NoError(t, err)
	defer cleanup(t)

	type domainPair struct {
		domain string
		ip     string
	}

	list := []domainPair{
		{"foo.org", "198.18.0.4"},
		{"bar.org", "198.18.0.5"},
		{"foo.org", "198.18.0.4"},
		{"foo.mihomo.dev", "1.1.1.1"},
	}

	for _, pair := range list {
		rr, err := exchange("127.0.0.1:8553", pair.domain, dns.TypeA)
		require.NoError(t, err)
		require.NotEmpty(t, rr)
		require.IsType(t, &dns.A{}, rr[0])
		record := rr[0].(*dns.A)
		assert.Equal(t, pair.ip, record.A.String())
	}

	rr, err := exchange("127.0.0.1:8553", "2606-4700-4700--1111.sslip.io", dns.TypeAAAA)
	require.NoError(t, err)
	require.NotEmpty(t, rr)
	require.IsType(t, &dns.AAAA{}, rr[0])
	assert.Equal(t, "2606:4700:4700::1111", rr[0].(*dns.AAAA).AAAA.String())
}
