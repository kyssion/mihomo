// Package audit implements a bounded, persisted log of mutating API actions.
package audit

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/hub/redact"
)

const maxEntries = 500

// Entry describes one audited API operation.
type Entry struct {
	ID         int64     `json:"id"`
	Time       time.Time `json:"time"`
	Category   string    `json:"category"`
	Action     string    `json:"action"`
	Method     string    `json:"method"`
	Path       string    `json:"path"`
	Target     string    `json:"target,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	Result     string    `json:"result"`
	Error      string    `json:"error,omitempty"`
	RemoteAddr string    `json:"remoteAddr,omitempty"`
	DurationMs int64     `json:"durationMs,omitempty"`
}

// Filter selects audit entries for listing.
type Filter struct {
	Category string
	Action   string
	Result   string
	Query    string
}

// Store keeps the most recent audit entries in memory and appends them to a
// JSON-lines file when a path is configured.
type Store struct {
	mu      sync.Mutex
	path    string
	entries []Entry
	nextID  int64
}

// NewStore creates an in-memory audit store.
func NewStore() *Store {
	return &Store{entries: make([]Entry, 0), nextID: 1}
}

// Open loads an existing JSONL audit file into a store. A missing file is not
// an error; it will be created on the first record.
func Open(path string) (*Store, error) {
	s := NewStore()
	if strings.TrimSpace(path) == "" {
		return s, nil
	}
	s.path = path
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var entry Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if entry.ID >= s.nextID {
			s.nextID = entry.ID + 1
		}
		redactEntry(&entry)
		s.entries = append(s.entries, entry)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(s.entries) > maxEntries {
		s.entries = append([]Entry(nil), s.entries[len(s.entries)-maxEntries:]...)
	}
	return s, nil
}

func redactEntry(entry *Entry) {
	if entry == nil {
		return
	}
	entry.Target = redact.Text(entry.Target)
	entry.Detail = redact.Text(entry.Detail)
	entry.Error = redact.Text(entry.Error)
	entry.Path = redact.Text(entry.Path)
}

// Record appends an entry, sanitizes sensitive fields and persists it.
func (s *Store) Record(entry Entry) Entry {
	if s == nil {
		return entry
	}
	if entry.Time.IsZero() {
		entry.Time = time.Now()
	}
	if entry.Result == "" {
		entry.Result = "ok"
	}
	redactEntry(&entry)

	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ID == 0 {
		entry.ID = s.nextID
		s.nextID++
	} else if entry.ID >= s.nextID {
		s.nextID = entry.ID + 1
	}
	s.entries = append(s.entries, entry)
	trimmed := false
	if len(s.entries) > maxEntries {
		s.entries = append([]Entry(nil), s.entries[len(s.entries)-maxEntries:]...)
		trimmed = true
	}
	if s.path != "" {
		if trimmed {
			s.rewriteLocked()
		} else {
			s.appendLocked(entry)
		}
	}
	return entry
}

func (s *Store) rewriteLocked() {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmp, err := os.CreateTemp(dir, ".audit-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return
	}
	for _, entry := range s.entries {
		data, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		if _, err := tmp.Write(append(data, '\n')); err != nil {
			_ = tmp.Close()
			return
		}
	}
	if err := tmp.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return
	}
	cleanup = false
}

func (s *Store) appendLocked(entry Entry) {
	data, err := json.Marshal(entry)
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}

// List returns matching entries newest first together with the total match
// count before the limit is applied.
func (s *Store) List(limit int, filter Filter) ([]Entry, int) {
	if limit <= 0 {
		limit = 100
	}
	if limit > maxEntries {
		limit = maxEntries
	}
	if s == nil {
		return []Entry{}, 0
	}
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	matched := make([]Entry, 0)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.entries) - 1; i >= 0; i-- {
		entry := s.entries[i]
		if filter.Category != "" && entry.Category != filter.Category {
			continue
		}
		if filter.Action != "" && entry.Action != filter.Action {
			continue
		}
		if filter.Result != "" && entry.Result != filter.Result {
			continue
		}
		if query != "" {
			haystack := strings.ToLower(strings.Join([]string{
				entry.Category, entry.Action, entry.Target, entry.Detail,
				entry.Error, entry.Method, entry.Path, entry.RemoteAddr,
			}, " "))
			if !strings.Contains(haystack, query) {
				continue
			}
		}
		matched = append(matched, entry)
	}
	total := len(matched)
	if len(matched) > limit {
		matched = matched[:limit]
	}
	if len(matched) == 0 {
		return []Entry{}, total
	}
	return matched, total
}

// FilePath returns the persistence path of the store.
func (s *Store) FilePath() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path
}
