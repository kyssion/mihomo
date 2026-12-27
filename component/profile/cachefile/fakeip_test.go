package cachefile

import (
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/metacubex/bbolt"
)

func TestListFakeIP(t *testing.T) {
	db, err := bbolt.Open(filepath.Join(t.TempDir(), "cache.db"), 0o600, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cache := &CacheFile{DB: db}

	v4a := netip.MustParseAddr("198.18.0.1")
	v4b := netip.MustParseAddr("198.18.0.2")
	v6 := netip.MustParseAddr("fc00::1")
	cache.FakeIpStore().PutByHost("b.example.com", v4b)
	cache.FakeIpStore().PutByHost("a.example.com", v4a)
	cache.FakeIpStore().PutByIP(v4a, "a.example.com")
	cache.FakeIpStore6().PutByHost("v6.example.com", v6)
	// offset metadata keys must not be listed.
	if err := db.Update(func(tx *bbolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists(bucketFakeip)
		if err != nil {
			return err
		}
		return bucket.Put([]byte("key-offset-fake-ip"), []byte{1, 2, 3, 4})
	}); err != nil {
		t.Fatal(err)
	}

	entries, err := cache.ListFakeIP()
	if err != nil {
		t.Fatalf("ListFakeIP: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 fake-ip entries, got %+v", entries)
	}
	want := []FakeIPEntry{
		{Host: "a.example.com", IP: v4a.String(), Family: "ipv4"},
		{Host: "b.example.com", IP: v4b.String(), Family: "ipv4"},
		{Host: "v6.example.com", IP: v6.String(), Family: "ipv6"},
	}
	for i := range want {
		if entries[i] != want[i] {
			t.Fatalf("entry %d mismatch: got %+v want %+v", i, entries[i], want[i])
		}
	}
}

func TestFlushFakeIPNilDatabase(t *testing.T) {
	var nilStore *FakeIpStore
	if err := nilStore.FlushFakeIP(); err == nil {
		t.Fatal("expected nil store flush to return an error")
	}
	if err := (&FakeIpStore{}).FlushFakeIP(); err == nil {
		t.Fatal("expected uninitialized store flush to return an error")
	}
}
