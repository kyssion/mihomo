package statistic

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

func BenchmarkLeave(b *testing.B) {
	m := &Manager{}
	tr := &tcpTracker{TrackerInfo: &TrackerInfo{}}
	for i := 0; i < 250; i++ {
		binary.BigEndian.PutUint64(tr.UUID[:], uint64(i))
		m.Leave(tr)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		binary.BigEndian.PutUint64(tr.UUID[:], uint64(i+250))
		m.Leave(tr)
	}
}

func BenchmarkSnapshot(b *testing.B) { benchmarkFrame(b, func(m *Manager) any { return m.Snapshot() }) }
func BenchmarkSummary(b *testing.B)  { benchmarkFrame(b, func(m *Manager) any { return m.Summary() }) }
func BenchmarkDeltaIdle(b *testing.B) {
	var stream ConnectionStream
	benchmarkFrame(b, func(m *Manager) any { return stream.Next(m) })
}

func BenchmarkDeltaBusy(b *testing.B) {
	var stream ConnectionStream
	benchmarkFrame(b, func(m *Manager) any {
		m.Range(func(c Tracker) bool { c.Info().UploadTotal.Add(1); return true })
		return stream.Next(m)
	})
}

func benchmarkFrame(b *testing.B, frame func(*Manager) any) {
	m := &Manager{}
	now := time.Now()
	for i := 0; i < 5000; i++ {
		t := &tcpTracker{TrackerInfo: &TrackerInfo{
			Start: now.Add(-time.Duration(i) * time.Second), Chain: C.Chain{"Node", "Proxy"}, Rule: "DomainSuffix", RulePayload: "example.org",
			Metadata: &C.Metadata{Host: "example.org", DstPort: 443, SrcPort: uint16(i + 1024), NetWork: C.TCP, Type: C.HTTP},
		}}
		binary.BigEndian.PutUint64(t.UUID[:], uint64(i))
		m.Join(t)
	}
	var buf bytes.Buffer
	encode := func() {
		buf.Reset()
		if err := json.NewEncoder(&buf).Encode(frame(m)); err != nil {
			b.Fatal(err)
		}
	}
	encode()
	encode()
	b.ReportAllocs()
	b.ResetTimer()
	b.ReportMetric(float64(buf.Len()), "bytes/frame")
	for i := 0; i < b.N; i++ {
		encode()
	}
}
