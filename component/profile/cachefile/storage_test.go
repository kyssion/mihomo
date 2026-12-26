package cachefile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/metacubex/bbolt"
)

func TestStorageListSetDelete(t *testing.T) {
	db, err := bbolt.Open(filepath.Join(t.TempDir(), "cache.db"), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := &CacheFile{DB: db}

	entries, err := cache.ListStorage()
	if err != nil {
		t.Fatalf("ListStorage: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected empty storage, got %+v", entries)
	}

	if err := cache.SetStorage("demo", []byte(`{"hello":"world"}`)); err != nil {
		t.Fatalf("SetStorage: %v", err)
	}
	entries, err = cache.ListStorage()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Key != "demo" || entries[0].Size != len(`{"hello":"world"}`) || entries[0].UpdatedAt.IsZero() {
		t.Fatalf("unexpected storage entries: %+v", entries)
	}
	if got := string(cache.GetStorage("demo")); got != `{"hello":"world"}` {
		t.Fatalf("unexpected storage value: %q", got)
	}
	if err := cache.SetStorage(strings.Repeat("k", 65), []byte(`1`)); err == nil {
		t.Fatal("expected key length validation error")
	}
	if err := cache.DeleteStorage("demo"); err != nil {
		t.Fatalf("DeleteStorage: %v", err)
	}
	entries, err = cache.ListStorage()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected storage to be empty after delete, got %+v", entries)
	}
}
