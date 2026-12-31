package route

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/gobwas/ws"
	"github.com/metacubex/http/httptest"
	C "github.com/metacubex/mihomo/constant"
	RC "github.com/metacubex/mihomo/rules/common"
	RW "github.com/metacubex/mihomo/rules/wrapper"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

type shortTracker struct {
	statistic.Tracker
	info *statistic.TrackerInfo
}

func (c *shortTracker) ID() string { return c.info.UUID.String() }

func (c *shortTracker) Info() *statistic.TrackerInfo { return c.info }

func TestTopStatsShortConnection(t *testing.T) {
	a := &topStatsAccumulator{}
	m := &statistic.Manager{}
	m.SetCloseHandler(a.closed)
	a.scan(m)
	for i := 1; i <= 251; i++ {
		c := &shortTracker{info: &statistic.TrackerInfo{Metadata: &C.Metadata{Host: "sample.local"}}}
		binary.BigEndian.PutUint64(c.info.UUID[:], uint64(i))
		c.info.UploadTotal.Store(123)
		m.Join(c)
		if i == 1 {
			a.scan(m)
		}
		c.info.DownloadTotal.Store(11)
		m.Leave(c)
		m.Leave(c)
	}
	a.scan(m)
	for _, stat := range []*TopStat{a.domains["sample.local"], a.proxies["DIRECT"]} {
		if stat == nil || stat.Upload != 251*123 || stat.Download != 251*11 || stat.Connections != 251 {
			t.Fatalf("unexpected final counters: %+v", stat)
		}
	}
	closed := m.RecentlyClosed(500)
	if len(closed) != 200 || closed[0].UUID[7] != 251 || closed[199].UUID[7] != 52 || len(a.counted) != 0 || len(a.prev) != 0 {
		t.Fatal("incorrect eviction or residual active counters")
	}
}

func TestConnectionSocketCompatibility(t *testing.T) {
	server := httptest.NewServer(connectionRouter())
	defer server.Close()
	for _, delta := range []bool{false, true} {
		t.Run(strconv.FormatBool(delta), func(t *testing.T) {
			url := "ws" + strings.TrimPrefix(server.URL, "http") + "/?interval=10"
			if delta {
				url += "&delta=true"
			}
			conn, br, _, err := ws.Dial(context.Background(), url)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			var reader io.Reader = conn
			if br != nil {
				defer ws.PutReader(br)
				reader = br
			}
			for i := 0; i < 2; i++ {
				frame, err := ws.ReadFrame(reader)
				if err != nil {
					t.Fatal(err)
				}
				var data map[string]any
				if err := json.Unmarshal(frame.Payload, &data); err != nil {
					t.Fatal(err)
				}
				_, hasConnections := data["connections"]
				if !hasConnections || (data["delta"] == true) != (delta && i > 0) {
					t.Fatalf("frame %d: %v", i, data)
				}
			}
		})
	}
}

func TestStreamControlFrames(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(2 * time.Second))
	socket := &streamSocket{Conn: server, done: make(chan struct{})}
	go socket.watch(server)
	for _, op := range []ws.OpCode{ws.OpPing, ws.OpClose} {
		expected := ws.OpPong
		data := []byte("probe")
		if op == ws.OpClose {
			expected = op
			data = []byte{3, 232}
		}
		if err := ws.WriteFrame(client, ws.MaskFrame(ws.NewFrame(op, true, data))); err != nil {
			t.Fatal(err)
		}
		frame, err := ws.ReadFrame(client)
		if err != nil || frame.Header.OpCode != expected || string(frame.Payload) != string(data) {
			t.Fatalf("unexpected response: %v, %v", frame, err)
		}
	}
	select {
	case <-socket.Done():
	case <-time.After(time.Second):
		t.Fatal("close frame did not stop stream")
	}
}

func TestRuleWindowSparseCounts(t *testing.T) {
	main := RW.NewIndexedRuleWrapper(RC.NewDomain("a.local", "DIRECT"), "rules", "a", 0).(*RW.RuleWrapper)
	sub := RW.NewIndexedRuleWrapper(RC.NewDomain("a.local", "DIRECT"), "sub", "a", 0).(*RW.RuleWrapper)
	old, groups, p := tunnel.UpdateRules([]C.Rule{main}, map[string][]C.Rule{"sub": {sub}}, nil)
	defer tunnel.UpdateRules(old, groups, p)
	a := &ruleWindowTracker{stats: map[string]*ruleWindowStat{}}
	sub.Hit()
	a.sample()
	if len(a.stats) != 0 {
		t.Fatal("allocated a window for an untouched rule")
	}
	main.Hit()
	sub.Miss()
	a.sample()
	a.sample()
	if h, m := a.windowFor(ruleWindowKey(0, main), 300); h != 1 || m != 0 {
		t.Fatalf("main: %d/%d", h, m)
	}
	if h, m := a.windowFor(subRuleWindowKey("sub", 0, sub), 300); h != 0 || m != 1 {
		t.Fatalf("sub: %d/%d", h, m)
	}
	main.ResetStats()
	sub.ResetStats()
	a.reset()
	main.Miss()
	a.sample()
	if h, m := a.windowFor(ruleWindowKey(0, main), 300); h != 0 || m != 1 {
		t.Fatalf("after reset: %d/%d", h, m)
	}
}

func TestLogRequestCancellation(t *testing.T) {
	r := httptest.NewRequest("GET", "/logs?level=error", nil)
	ctx, cancel := context.WithCancel(r.Context())
	r = r.WithContext(ctx)
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { getLogs(w, r); close(done) }()
	time.Sleep(time.Millisecond * 20)
	cancel()
	if ctx.Err() == nil {
		t.Fatal("need canceled context")
	}
	select {
	case <-done:
	case <-time.After(100 * time.Millisecond):
		t.Fatalf("handler still running after cancel")
	}
}

func BenchmarkSample(b *testing.B)       { benchmarkSample(b, false) }
func BenchmarkSampleActive(b *testing.B) { benchmarkSample(b, true) }

func benchmarkSample(b *testing.B, active bool) {
	r := make([]C.Rule, 50000)
	for i := range r {
		v := strconv.Itoa(i) + ".local"
		r[i] = RW.NewIndexedRuleWrapper(RC.NewDomain(v, "DIRECT"), "", v, 0)
		if active {
			r[i].(*RW.RuleWrapper).Miss()
		}
	}
	old, s, p := tunnel.UpdateRules(r, nil, nil)
	defer tunnel.UpdateRules(old, s, p)
	a := &ruleWindowTracker{stats: map[string]*ruleWindowStat{}}
	a.sample()
	if active {
		for _, rule := range r {
			rule.(*RW.RuleWrapper).Miss()
		}
		a.sample()
	}
	b.ReportAllocs()
	b.ResetTimer()
	b.ReportMetric(float64(unsafe.Sizeof(ruleSample{})), "B/index")
	b.ReportMetric(float64(len(a.stats)), "windows")
	for i := 0; i < b.N; i++ {
		a.sample()
	}
}
