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
	historyMu                 sync.Mutex
	historyRecords            [historyCapacity]Record
	historyNext, historyCount int
)

func appendHistory(level LogLevel, payload string) {
	historyMu.Lock()
	historyRecords[historyNext] = Record{
		Time:    time.Now(),
		Level:   level.String(),
		Payload: payload,
	}
	historyNext = (historyNext + 1) % historyCapacity
	if historyCount < historyCapacity {
		historyCount++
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
	if limit > historyCount {
		limit = historyCount
	}
	start := (historyNext + historyCapacity - limit) % historyCapacity
	out := make([]Record, limit)
	n := copy(out, historyRecords[start:])
	copy(out[n:], historyRecords[:limit-n])
	return out
}

// ClearHistoryForTest clears captured records; intended for unit tests.
func ClearHistoryForTest() {
	historyMu.Lock()
	historyRecords = [historyCapacity]Record{}
	historyCount, historyNext = 0, 0
	historyMu.Unlock()
}
