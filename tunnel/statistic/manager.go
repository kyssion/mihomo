package statistic

import (
	"os"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/atomic"
	"github.com/metacubex/mihomo/common/xsync"
	"github.com/metacubex/mihomo/component/memory"
	C "github.com/metacubex/mihomo/constant"

	"github.com/gofrs/uuid/v5"
)

const maxRecentClosedConnections = 200

// ClosedConnection is a snapshot of a connection at the time it was closed.
// It mirrors the TrackerInfo JSON shape and adds closedAt for history views.
type ClosedConnection struct {
	UUID          uuid.UUID  `json:"id"`
	Metadata      C.Metadata `json:"metadata"`
	Upload        int64      `json:"upload"`
	Download      int64      `json:"download"`
	Start         time.Time  `json:"start"`
	ClosedAt      time.Time  `json:"closedAt"`
	Chain         C.Chain    `json:"chains"`
	ProviderChain C.Chain    `json:"providerChains"`
	Rule          string     `json:"rule"`
	RulePayload   string     `json:"rulePayload"`
}

var DefaultManager *Manager

func init() {
	DefaultManager = &Manager{
		uploadTemp:    atomic.NewInt64(0),
		downloadTemp:  atomic.NewInt64(0),
		uploadBlip:    atomic.NewInt64(0),
		downloadBlip:  atomic.NewInt64(0),
		uploadTotal:   atomic.NewInt64(0),
		downloadTotal: atomic.NewInt64(0),
		pid:           int32(os.Getpid()),
	}

	go DefaultManager.handle()
}

type Manager struct {
	connections   xsync.Map[string, Tracker]
	uploadTemp    atomic.Int64
	downloadTemp  atomic.Int64
	uploadBlip    atomic.Int64
	downloadBlip  atomic.Int64
	uploadTotal   atomic.Int64
	downloadTotal atomic.Int64
	pid           int32
	memory        atomic.Uint64

	closedMu sync.Mutex
	closed   []ClosedConnection
}

func (m *Manager) Join(c Tracker) {
	m.connections.Store(c.ID(), c)
}

func (m *Manager) Leave(c Tracker) {
	m.connections.Delete(c.ID())
	info := c.Info()
	if info == nil {
		return
	}
	closed := ClosedConnection{
		UUID:          info.UUID,
		Upload:        info.UploadTotal.Load(),
		Download:      info.DownloadTotal.Load(),
		Start:         info.Start,
		ClosedAt:      time.Now(),
		Chain:         append(C.Chain(nil), info.Chain...),
		ProviderChain: append(C.Chain(nil), info.ProviderChain...),
		Rule:          info.Rule,
		RulePayload:   info.RulePayload,
	}
	if info.Metadata != nil {
		closed.Metadata = *info.Metadata
	}
	m.closedMu.Lock()
	defer m.closedMu.Unlock()
	// Some connections can have Close called more than once (for example when
	// the peer closes while a manual close is in flight); keep only the first
	// snapshot per connection ID.
	for i := range m.closed {
		if m.closed[i].UUID == closed.UUID {
			return
		}
	}
	m.closed = append(m.closed, closed)
	if len(m.closed) > maxRecentClosedConnections {
		m.closed = append([]ClosedConnection(nil), m.closed[len(m.closed)-maxRecentClosedConnections:]...)
	}
}

// RecentlyClosed returns recently closed connections, newest first.
func (m *Manager) RecentlyClosed(limit int) []ClosedConnection {
	if limit <= 0 {
		limit = 50
	}
	if limit > maxRecentClosedConnections {
		limit = maxRecentClosedConnections
	}
	m.closedMu.Lock()
	defer m.closedMu.Unlock()
	count := len(m.closed)
	if count > limit {
		count = limit
	}
	result := make([]ClosedConnection, 0, count)
	for i := len(m.closed) - 1; i >= 0 && len(result) < count; i-- {
		result = append(result, m.closed[i])
	}
	return result
}

func (m *Manager) Get(id string) (c Tracker) {
	if value, ok := m.connections.Load(id); ok {
		c = value
	}
	return
}

func (m *Manager) Range(f func(c Tracker) bool) {
	m.connections.Range(func(key string, value Tracker) bool {
		return f(value)
	})
}

func (m *Manager) PushUploaded(size int64) {
	m.uploadTemp.Add(size)
	m.uploadTotal.Add(size)
}

func (m *Manager) PushDownloaded(size int64) {
	m.downloadTemp.Add(size)
	m.downloadTotal.Add(size)
}

func (m *Manager) Now() (up int64, down int64) {
	return m.uploadBlip.Load(), m.downloadBlip.Load()
}

func (m *Manager) Total() (up, down int64) {
	return m.uploadTotal.Load(), m.downloadTotal.Load()
}

func (m *Manager) Memory() uint64 {
	m.updateMemory()
	return m.memory.Load()
}

func (m *Manager) Snapshot() *Snapshot {
	var connections []*TrackerInfo
	m.Range(func(c Tracker) bool {
		connections = append(connections, c.Info())
		return true
	})
	return &Snapshot{
		UploadTotal:   m.uploadTotal.Load(),
		DownloadTotal: m.downloadTotal.Load(),
		Connections:   connections,
		Memory:        m.memory.Load(),
	}
}

func (m *Manager) updateMemory() {
	stat, err := memory.GetMemoryInfo(m.pid)
	if err != nil {
		return
	}
	m.memory.Store(stat.RSS)
}

func (m *Manager) ResetStatistic() {
	m.uploadTemp.Store(0)
	m.uploadBlip.Store(0)
	m.uploadTotal.Store(0)
	m.downloadTemp.Store(0)
	m.downloadBlip.Store(0)
	m.downloadTotal.Store(0)
}

func (m *Manager) handle() {
	ticker := time.NewTicker(time.Second)

	for range ticker.C {
		m.uploadBlip.Store(m.uploadTemp.Swap(0))
		m.downloadBlip.Store(m.downloadTemp.Swap(0))
	}
}

type Snapshot struct {
	DownloadTotal int64          `json:"downloadTotal"`
	UploadTotal   int64          `json:"uploadTotal"`
	Connections   []*TrackerInfo `json:"connections"`
	Memory        uint64         `json:"memory"`
}
