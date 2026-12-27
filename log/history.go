package log

import (
	"sync"
	"time"
)

const historyCapacity = 500

// Record is a captured log event with its timestamp for diagnostics export.
type Record struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Payload string    `json:"payload"`
}

var (
	historyMu      sync.Mutex
	historyRecords = make([]Record, 0, historyCapacity)
)

func appendHistory(level LogLevel, payload string) {
	historyMu.Lock()
	historyRecords = append(historyRecords, Record{
		Time:    time.Now(),
		Level:   level.String(),
		Payload: payload,
	})
	if len(historyRecords) > historyCapacity {
		historyRecords = append([]Record(nil), historyRecords[len(historyRecords)-historyCapacity:]...)
	}
	historyMu.Unlock()
}

// Recent returns up to limit recent log records ordered from oldest to newest.
func Recent(limit int) []Record {
	if limit <= 0 {
		limit = 200
	}
	if limit > historyCapacity {
		limit = historyCapacity
	}
	historyMu.Lock()
	defer historyMu.Unlock()
	start := len(historyRecords) - limit
	if start < 0 {
		start = 0
	}
	out := make([]Record, len(historyRecords)-start)
	copy(out, historyRecords[start:])
	return out
}

// ClearHistoryForTest clears captured records; intended for unit tests.
func ClearHistoryForTest() {
	historyMu.Lock()
	historyRecords = historyRecords[:0]
	historyMu.Unlock()
}
