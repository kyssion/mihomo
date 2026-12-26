package cachefile

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/metacubex/mihomo/log"

	"github.com/metacubex/bbolt"
	"github.com/vmihailenco/msgpack/v5"
)

const storageSizeLimit = 1024 * 1024
const storageKeySizeLimit = 64
const maxStorageEntries = storageSizeLimit / storageKeySizeLimit

type StorageData struct {
	Data []byte
	Time time.Time
}

type StorageMeta struct {
	Key       string    `json:"key"`
	Size      int       `json:"size"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ListStorage returns metadata for all custom storage entries.
func (c *CacheFile) ListStorage() ([]StorageMeta, error) {
	if c == nil || c.DB == nil {
		return []StorageMeta{}, errors.New("cache database is not available")
	}
	entries := make([]StorageMeta, 0)
	err := c.DB.View(func(t *bbolt.Tx) error {
		bucket := t.Bucket(bucketStorage)
		if bucket == nil {
			return nil
		}
		cursor := bucket.Cursor()
		for k, v := cursor.First(); k != nil; k, v = cursor.Next() {
			storage, err := decodeStorageData(v)
			if err != nil {
				continue
			}
			entries = append(entries, StorageMeta{
				Key:       string(k),
				Size:      len(storage.Data),
				UpdatedAt: storage.Time,
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list storage failed: %w", err)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].UpdatedAt.Equal(entries[j].UpdatedAt) {
			return entries[i].Key < entries[j].Key
		}
		return entries[i].UpdatedAt.After(entries[j].UpdatedAt)
	})
	return entries, nil
}

func decodeStorageData(v []byte) (StorageData, error) {
	var storage StorageData
	if err := msgpack.Unmarshal(v, &storage); err != nil {
		return StorageData{}, err
	}
	return storage, nil
}

func (c *CacheFile) GetStorage(key string) []byte {
	if c.DB == nil {
		return nil
	}
	var data []byte
	decodeFailed := false
	err := c.DB.View(func(t *bbolt.Tx) error {
		if bucket := t.Bucket(bucketStorage); bucket != nil {
			if v := bucket.Get([]byte(key)); v != nil {
				storage, err := decodeStorageData(v)
				if err != nil {
					decodeFailed = true
					return err
				}
				data = storage.Data
			}
		}
		return nil
	})
	if err != nil {
		log.Warnln("[CacheFile] read cache for key %s failed: %s", key, err.Error())
		if decodeFailed {
			_ = c.DeleteStorage(key)
		}
		return nil
	}
	return data
}

func (c *CacheFile) SetStorage(key string, data []byte) error {
	if c == nil || c.DB == nil {
		return errors.New("cache database is not available")
	}
	if len(key) == 0 || len(key) > storageKeySizeLimit {
		return fmt.Errorf("storage key must be 1-%d bytes", storageKeySizeLimit)
	}
	if len(data) > storageSizeLimit {
		return fmt.Errorf("payload exceeds %d bytes limit", storageSizeLimit)
	}
	keyBytes := []byte(key)
	payload, err := msgpack.Marshal(StorageData{
		Data: data,
		Time: time.Now(),
	})
	if err != nil {
		return fmt.Errorf("encode storage data failed: %w", err)
	}
	err = c.DB.Batch(func(t *bbolt.Tx) error {
		bucket, err := t.CreateBucketIfNotExists(bucketStorage)
		if err != nil {
			return err
		}
		type storageEntry struct {
			Key  string
			Data StorageData
		}

		entries := make(map[string]StorageData)
		usedSize := 0
		entryCount := 0
		corruptedKeys := make([][]byte, 0)
		c := bucket.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			storage, err := decodeStorageData(v)
			if err != nil {
				log.Warnln("[CacheFile] drop corrupted storage entry %s: %s", string(k), err.Error())
				corruptedKeys = append(corruptedKeys, append([]byte(nil), k...))
				continue
			}
			entryKey := string(k)
			entries[entryKey] = storage
			if entryKey != key {
				usedSize += len(storage.Data)
				entryCount++
			}
		}
		for _, k := range corruptedKeys {
			if err := bucket.Delete(k); err != nil {
				return err
			}
		}

		evictionQueue := make([]storageEntry, 0, len(entries))
		for entryKey, storage := range entries {
			if entryKey == key {
				continue
			}
			evictionQueue = append(evictionQueue, storageEntry{
				Key:  entryKey,
				Data: storage,
			})
		}
		sort.Slice(evictionQueue, func(i, j int) bool {
			left := evictionQueue[i]
			right := evictionQueue[j]
			if left.Data.Time.Equal(right.Data.Time) {
				return left.Key < right.Key
			}
			return left.Data.Time.Before(right.Data.Time)
		})

		for _, entry := range evictionQueue {
			if usedSize+len(data) <= storageSizeLimit && entryCount < maxStorageEntries {
				break
			}
			if err := bucket.Delete([]byte(entry.Key)); err != nil {
				return err
			}
			log.Infoln("[CacheFile] evict storage entry %s to make room for %s", entry.Key, key)
			usedSize -= len(entry.Data.Data)
			entryCount--
		}
		return bucket.Put(keyBytes, payload)
	})
	if err != nil {
		return fmt.Errorf("write storage to cache failed: %w", err)
	}
	return nil
}

func (c *CacheFile) DeleteStorage(key string) error {
	if c == nil || c.DB == nil {
		return errors.New("cache database is not available")
	}
	err := c.DB.Batch(func(t *bbolt.Tx) error {
		bucket := t.Bucket(bucketStorage)
		if bucket == nil {
			return nil
		}
		return bucket.Delete([]byte(key))
	})
	if err != nil {
		return fmt.Errorf("delete storage from cache failed: %w", err)
	}
	return nil
}
