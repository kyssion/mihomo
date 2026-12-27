package cachefile

import (
	"errors"
	"net/netip"
	"sort"

	"github.com/metacubex/mihomo/log"

	"github.com/metacubex/bbolt"
)

// FakeIPEntry is one persisted Fake-IP host mapping.
type FakeIPEntry struct {
	Host   string `json:"host"`
	IP     string `json:"ip"`
	Family string `json:"family"`
}

type FakeIpStore struct {
	*CacheFile
	bucketName []byte
}

func (c *CacheFile) FakeIpStore() *FakeIpStore {
	return &FakeIpStore{c, bucketFakeip}
}

func (c *CacheFile) FakeIpStore6() *FakeIpStore {
	return &FakeIpStore{c, bucketFakeip6}
}

func (c *FakeIpStore) GetByHost(host string) (ip netip.Addr, exist bool) {
	if c.DB == nil {
		return
	}
	c.DB.View(func(t *bbolt.Tx) error {
		if bucket := t.Bucket(c.bucketName); bucket != nil {
			if v := bucket.Get([]byte(host)); v != nil {
				ip, exist = netip.AddrFromSlice(v)
			}
		}
		return nil
	})
	return
}

func (c *FakeIpStore) PutByHost(host string, ip netip.Addr) {
	if c.DB == nil {
		return
	}
	err := c.DB.Batch(func(t *bbolt.Tx) error {
		bucket, err := t.CreateBucketIfNotExists(c.bucketName)
		if err != nil {
			return err
		}
		return bucket.Put([]byte(host), ip.AsSlice())
	})
	if err != nil {
		log.Warnln("[CacheFile] write cache to %s failed: %s", c.DB.Path(), err.Error())
	}
}

func (c *FakeIpStore) GetByIP(ip netip.Addr) (host string, exist bool) {
	if c.DB == nil {
		return
	}
	c.DB.View(func(t *bbolt.Tx) error {
		if bucket := t.Bucket(c.bucketName); bucket != nil {
			if v := bucket.Get(ip.AsSlice()); v != nil {
				host, exist = string(v), true
			}
		}
		return nil
	})
	return
}

func (c *FakeIpStore) PutByIP(ip netip.Addr, host string) {
	if c.DB == nil {
		return
	}
	err := c.DB.Batch(func(t *bbolt.Tx) error {
		bucket, err := t.CreateBucketIfNotExists(c.bucketName)
		if err != nil {
			return err
		}
		return bucket.Put(ip.AsSlice(), []byte(host))
	})
	if err != nil {
		log.Warnln("[CacheFile] write cache to %s failed: %s", c.DB.Path(), err.Error())
	}
}

func (c *FakeIpStore) DelByIP(ip netip.Addr) {
	if c.DB == nil {
		return
	}

	addr := ip.AsSlice()
	err := c.DB.Batch(func(t *bbolt.Tx) error {
		bucket, err := t.CreateBucketIfNotExists(c.bucketName)
		if err != nil {
			return err
		}
		host := bucket.Get(addr)
		err = bucket.Delete(addr)
		if len(host) > 0 {
			if err = bucket.Delete(host); err != nil {
				return err
			}
		}
		return err
	})
	if err != nil {
		log.Warnln("[CacheFile] write cache to %s failed: %s", c.DB.Path(), err.Error())
	}
}

func isPrintableHostKey(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < 0x21 || r == 0x7f {
			return false
		}
	}
	return true
}

func (c *FakeIpStore) FlushFakeIP() error {
	if c == nil || c.CacheFile == nil || c.DB == nil {
		return errors.New("cache database is not available")
	}
	err := c.DB.Batch(func(t *bbolt.Tx) error {
		bucket := t.Bucket(c.bucketName)
		if bucket == nil {
			return nil
		}
		return t.DeleteBucket(c.bucketName)
	})
	return err
}

// List returns all persisted Fake-IP host mappings in this store's bucket.
func (c *FakeIpStore) List() ([]FakeIPEntry, error) {
	if c == nil || c.CacheFile == nil || c.DB == nil {
		return []FakeIPEntry{}, errors.New("cache database is not available")
	}
	family := "ipv4"
	addrLen := 4
	if string(c.bucketName) == string(bucketFakeip6) {
		family = "ipv6"
		addrLen = 16
	}
	entries := make([]FakeIPEntry, 0)
	err := c.DB.View(func(t *bbolt.Tx) error {
		bucket := t.Bucket(c.bucketName)
		if bucket == nil {
			return nil
		}
		cursor := bucket.Cursor()
		for k, v := cursor.First(); k != nil; k, v = cursor.Next() {
			key := string(k)
			if key == "key-offset-fake-ip" || key == "key-cycle-fake-ip" {
				continue
			}
			// A bucket stores both host -> IP and IP bytes -> host entries.
			// Host mappings are keyed by a printable hostname and hold a
			// 4-byte (v4) / 16-byte (v6) address value.
			if len(v) != addrLen || !isPrintableHostKey(key) {
				continue
			}
			if _, err := netip.ParseAddr(key); err == nil {
				continue
			}
			addr, ok := netip.AddrFromSlice(v)
			if !ok || !addr.IsValid() {
				continue
			}
			entries = append(entries, FakeIPEntry{
				Host:   key,
				IP:     addr.String(),
				Family: family,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Host == entries[j].Host {
			return entries[i].IP < entries[j].IP
		}
		return entries[i].Host < entries[j].Host
	})
	return entries, nil
}

// ListFakeIP returns all persisted Fake-IP host mappings sorted by host.
func (c *CacheFile) ListFakeIP() ([]FakeIPEntry, error) {
	if c == nil || c.DB == nil {
		return []FakeIPEntry{}, errors.New("cache database is not available")
	}
	entries := make([]FakeIPEntry, 0)
	v4, err := c.FakeIpStore().List()
	if err != nil {
		return nil, err
	}
	v6, err := c.FakeIpStore6().List()
	if err != nil {
		return nil, err
	}
	entries = append(entries, v4...)
	entries = append(entries, v6...)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Host == entries[j].Host {
			return entries[i].IP < entries[j].IP
		}
		return entries[i].Host < entries[j].Host
	})
	return entries, nil
}
