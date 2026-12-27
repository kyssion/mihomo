package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreRecordFilterPersistAndRedact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	store.Record(Entry{
		Category: "config-source",
		Action:   "config-source.activate",
		Target:   "remote-sub",
		Detail:   "url=https://user:pass@example.com/sub?token=secret-token",
		Result:   "ok",
		Method:   "POST",
		Path:     "/config-sources/remote-sub/activate",
	})
	store.Record(Entry{
		Category: "service",
		Action:   "service.update",
		Detail:   "secret=super-secret",
		Result:   "error",
		Error:    "Authorization: Bearer bearer-secret failed",
		Method:   "PUT",
		Path:     "/service",
	})

	entries, total := store.List(10, Filter{})
	if total != 2 || len(entries) != 2 {
		t.Fatalf("unexpected list result: total=%d len=%d", total, len(entries))
	}
	if entries[0].Action != "service.update" || entries[1].Action != "config-source.activate" {
		t.Fatalf("expected newest first, got %+v", entries)
	}
	for _, entry := range entries {
		combined := entry.Target + " " + entry.Detail + " " + entry.Error
		for _, secret := range []string{"user", "pass", "secret-token", "super-secret", "bearer-secret"} {
			if strings.Contains(combined, secret) {
				t.Fatalf("audit entry leaked %q: %+v", secret, entry)
			}
		}
	}

	filtered, total := store.List(10, Filter{Category: "service", Result: "error", Query: "bearer"})
	if total != 1 || len(filtered) != 1 || filtered[0].Action != "service.update" {
		t.Fatalf("unexpected filtered result: total=%d entries=%+v", total, filtered)
	}
	limited, total := store.List(1, Filter{})
	if total != 2 || len(limited) != 1 || limited[0].Action != "service.update" {
		t.Fatalf("unexpected limited result: total=%d entries=%+v", total, limited)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	loaded, total := reopened.List(10, Filter{})
	if total != 2 || len(loaded) != 2 || loaded[0].ID != entries[0].ID {
		t.Fatalf("persisted entries mismatch: total=%d loaded=%+v", total, loaded)
	}
}

func TestStoreBoundsPersistedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < maxEntries+25; i++ {
		store.Record(Entry{Category: "test", Action: "test.action", Result: "ok"})
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := 0
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) != "" {
			lines++
		}
	}
	if lines != maxEntries {
		t.Fatalf("expected persisted audit file to be bounded to %d lines, got %d", maxEntries, lines)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	entries, total := reopened.List(maxEntries, Filter{})
	if total != maxEntries || len(entries) != maxEntries {
		t.Fatalf("unexpected reloaded audit entries: total=%d len=%d", total, len(entries))
	}
}
