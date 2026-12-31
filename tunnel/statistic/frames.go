package statistic

import "github.com/gofrs/uuid/v5"

type Summary struct {
	Snapshot
	ConnectionCount int `json:"connectionCount"`
}

// Summary retains only the six most recent connections for the overview.
func (m *Manager) Summary() *Summary {
	const limit = 6
	recent := make([]*TrackerInfo, 0, limit)
	count := 0
	m.Range(func(c Tracker) bool {
		count++
		info := c.Info()
		i := len(recent)
		for i > 0 && info.Start.After(recent[i-1].Start) {
			i--
		}
		if i < limit {
			if len(recent) < limit {
				recent = append(recent, nil)
			}
			copy(recent[i+1:], recent[i:])
			recent[i] = info
		}
		return true
	})
	return &Summary{Snapshot: m.snapshotWith(recent), ConnectionCount: count}
}

type counterUpdate struct {
	ID       uuid.UUID `json:"id"`
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
}

type ConnectionFrame struct {
	Snapshot
	Delta   bool            `json:"delta,omitempty"`
	Updated []counterUpdate `json:"updated,omitempty"`
	Removed []uuid.UUID     `json:"removed,omitempty"`
}

type lastSample struct {
	upload, download int64
	seen             bool
}

// ConnectionStream belongs to one subscriber. Its first frame is a full
// snapshot. Later frames send metadata only for newly observed IDs.
type ConnectionStream struct {
	previous map[uuid.UUID]lastSample
	seen     bool
}

func (s *ConnectionStream) Next(m *Manager) *ConnectionFrame {
	frame := &ConnectionFrame{Delta: s.previous != nil}
	if s.previous == nil {
		s.previous = make(map[uuid.UUID]lastSample)
	}
	s.seen = !s.seen
	var added []*TrackerInfo
	m.Range(func(c Tracker) bool {
		info := c.Info()
		id := info.UUID
		up, down := info.UploadTotal.Load(), info.DownloadTotal.Load()
		if last, ok := s.previous[id]; !ok {
			added = append(added, info)
		} else if last.upload != up || last.download != down {
			frame.Updated = append(frame.Updated, counterUpdate{id, up, down})
		}
		s.previous[id] = lastSample{up, down, s.seen}
		return true
	})
	for id, last := range s.previous {
		if last.seen != s.seen {
			frame.Removed = append(frame.Removed, id)
			delete(s.previous, id)
		}
	}
	frame.Snapshot = m.snapshotWith(added)
	return frame
}
