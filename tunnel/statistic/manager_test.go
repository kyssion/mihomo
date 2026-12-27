package statistic

import (
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"

	"github.com/gofrs/uuid/v5"
)

func TestRecentlyClosedHistory(t *testing.T) {
	m := &Manager{}
	now := time.Now()
	ids := make([]uuid.UUID, 0, 3)
	for i := 0; i < 3; i++ {
		id := uuid.Must(uuid.NewV4())
		ids = append(ids, id)
		meta := &C.Metadata{Host: "example.com", DstPort: uint16(80 + i)}
		info := &TrackerInfo{
			UUID:          id,
			Metadata:      meta,
			Start:         now.Add(-time.Duration(i) * time.Minute),
			Chain:         C.Chain{"Proxy", "Node"},
			ProviderChain: C.Chain{"provider"},
			Rule:          "Domain",
			RulePayload:   "example.com",
		}
		info.UploadTotal.Store(int64(100 + i))
		info.DownloadTotal.Store(int64(200 + i))
		tracker := &tcpTracker{TrackerInfo: info, manager: m}
		m.Leave(tracker)
		// Repeated Close/Leave calls must not duplicate history entries.
		m.Leave(tracker)
		// Mutating the original metadata after closing must not mutate history.
		meta.Host = "changed"
	}

	closed := m.RecentlyClosed(2)
	if len(closed) != 2 {
		t.Fatalf("expected 2 recent entries, got %d", len(closed))
	}
	if closed[0].UUID != ids[2] || closed[1].UUID != ids[1] {
		t.Fatalf("expected entries newest first, got %s, %s", closed[0].UUID, closed[1].UUID)
	}
	if closed[0].Metadata.Host != "example.com" || closed[0].Upload != 102 || closed[0].Download != 202 {
		t.Fatalf("unexpected closed snapshot: %+v", closed[0])
	}
	if len(closed[0].Chain) != 2 || closed[0].Chain[0] != "Proxy" || closed[0].Rule != "Domain" {
		t.Fatalf("unexpected closed connection fields: %+v", closed[0])
	}
	if closed[0].ClosedAt.IsZero() {
		t.Fatal("expected closedAt to be set")
	}
}
