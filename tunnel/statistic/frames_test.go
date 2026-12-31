package statistic

import (
	"testing"
	"time"
)

func TestConnectionFrames(t *testing.T) {
	m := new(Manager)
	var stream ConnectionStream
	var first *tcpTracker
	for i := 0; i < 10; i++ {
		tr := &tcpTracker{TrackerInfo: &TrackerInfo{Start: time.Unix(int64(i), 0)}}
		tr.UUID[0] = byte(i)
		if i == 0 {
			first = tr
		}
		m.Join(tr)
	}
	summary := m.Summary()
	if summary.ConnectionCount != 10 || len(summary.Connections) != 6 {
		t.Fatal(summary)
	}
	for i, info := range summary.Connections {
		if info.UUID[0] != byte(9-i) {
			t.Fatal("recent connections out of order")
		}
	}
	frame := stream.Next(m)
	if frame.Delta || len(frame.Connections) != 10 {
		t.Fatal(frame)
	}
	first.UploadTotal.Add(10)
	added := &tcpTracker{TrackerInfo: &TrackerInfo{}}
	added.UUID[0] = 11
	m.Join(added)
	frame = stream.Next(m)
	if !frame.Delta || len(frame.Connections) != 1 || frame.Connections[0] != added.Info() ||
		len(frame.Updated) != 1 || frame.Updated[0].Upload != 10 || frame.Updated[0].ID != first.UUID {
		t.Fatal(frame)
	}
	m.Leave(first)
	frame = stream.Next(m)
	if len(frame.Removed) != 1 || frame.Removed[0] != first.UUID || len(frame.Updated) > 0 || len(frame.Connections) > 0 {
		t.Fatal(frame)
	}
	frame = stream.Next(m)
	if !frame.Delta || len(frame.Removed)+len(frame.Updated)+len(frame.Connections) != 0 {
		t.Fatal(frame)
	}
	if len(m.Snapshot().Connections) != 10 {
		t.Fatal("legacy snapshot changed")
	}
}
