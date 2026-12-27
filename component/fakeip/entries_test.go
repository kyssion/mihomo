package fakeip

import (
	"net/netip"
	"testing"
)

func TestPoolEntriesMemoryStore(t *testing.T) {
	pool, err := New(Options{IPNet: netip.MustParsePrefix("198.18.0.0/16"), Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	ip1 := pool.Lookup("b.example.com")
	ip2 := pool.Lookup("a.example.com")
	entries := pool.Entries()
	if len(entries) != 2 {
		t.Fatalf("expected 2 entries, got %+v", entries)
	}
	if entries[0].Host != "a.example.com" || entries[0].IP != ip2 ||
		entries[1].Host != "b.example.com" || entries[1].IP != ip1 {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}
