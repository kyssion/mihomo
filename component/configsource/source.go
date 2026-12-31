package configsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metacubex/http"

	"github.com/metacubex/mihomo/component/dialer"
	mihomoHttp "github.com/metacubex/mihomo/component/http"
	"github.com/metacubex/mihomo/component/proxydialer"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
)

const cacheDirName = "config-sources"

const (
	CacheSourceLocal  = "local"
	CacheSourceRemote = "remote"
)

// RemoteMeta stores metadata about the cached remote configuration snapshot.
type RemoteMeta struct {
	Name                 string    `json:"name"`
	SourceType           string    `json:"sourceType,omitempty"`
	URLHash              string    `json:"urlHash,omitempty"`
	UpdatedAt            time.Time `json:"updatedAt"`
	CheckedAt            time.Time `json:"checkedAt"`
	ETag                 string    `json:"etag,omitempty"`
	LastModified         string    `json:"lastModified,omitempty"`
	Size                 int       `json:"size"`
	SHA256               string    `json:"sha256,omitempty"`
	SubscriptionUserInfo string    `json:"subscriptionUserInfo,omitempty"`
}

// FetchResult is the result of a remote config fetch.
type FetchResult struct {
	Data      []byte
	Meta      RemoteMeta
	Changed   bool
	NotModify bool
}

// SafeName converts an arbitrary source name into a safe file name fragment.
func SafeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
		if b.Len() >= 48 {
			break
		}
	}
	if b.Len() == 0 {
		b.WriteString("source")
	}
	base := b.String()
	// Avoid Windows reserved device names (CON, NUL, COM1, ...), including
	// names like "NUL." that become reserved once the suffix is appended.
	if isWindowsReservedName(base) {
		base = "_" + base
	}
	sum := sha256.Sum256([]byte(name))
	return base + "-" + hex.EncodeToString(sum[:4])
}

func isWindowsReservedName(name string) bool {
	stem := name
	if i := strings.IndexByte(stem, '.'); i >= 0 {
		stem = stem[:i]
	}
	stem = strings.TrimRight(stem, " ")
	upper := strings.ToUpper(stem)
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) && upper[3] >= '1' && upper[3] <= '9' {
		return true
	}
	return false
}

func cacheBase(homeDir, name string) string {
	return filepath.Join(homeDir, cacheDirName, SafeName(name))
}

// SnapshotPath returns the path where a remote source's cached YAML is stored.
func SnapshotPath(homeDir, name string) string {
	return cacheBase(homeDir, name) + ".yaml"
}

// MetaPath returns the path where a remote source's metadata is stored.
func MetaPath(homeDir, name string) string {
	return cacheBase(homeDir, name) + ".json"
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return os.Chmod(path, perm)
}

// URLHash returns the short stable URL fingerprint stored in remote cache metadata.
func URLHash(rawURL string) string {
	urlSum := sha256.Sum256([]byte(rawURL))
	return hex.EncodeToString(urlSum[:8])
}

// CacheMatchesURL reports whether cached metadata is a remote snapshot for
// rawURL. Legacy remote metadata (empty SourceType) is accepted only when it
// already carries a matching URLHash; local source state never matches.
func CacheMatchesURL(meta RemoteMeta, rawURL string) bool {
	if meta.SourceType != "" && meta.SourceType != CacheSourceRemote {
		return false
	}
	if meta.URLHash == "" {
		return false
	}
	return meta.URLHash == URLHash(rawURL)
}

// CacheMatchesLocal reports whether metadata is local source state.
func CacheMatchesLocal(meta RemoteMeta) bool {
	return meta.SourceType == CacheSourceLocal || (meta.SourceType == "" && meta.URLHash == "")
}

// ReadRemoteCache reads the cached snapshot and metadata for a remote source.
func ReadRemoteCache(homeDir, name string) ([]byte, RemoteMeta, error) {
	var meta RemoteMeta
	metaBuf, err := os.ReadFile(MetaPath(homeDir, name))
	if err != nil {
		return nil, meta, err
	}
	if err := json.Unmarshal(metaBuf, &meta); err != nil {
		return nil, meta, err
	}
	data, err := os.ReadFile(SnapshotPath(homeDir, name))
	if err != nil {
		return nil, meta, err
	}
	sum := sha256.Sum256(data)
	actual := hex.EncodeToString(sum[:])
	if meta.SHA256 == "" {
		meta.SHA256 = actual
	} else if meta.SHA256 != actual {
		return nil, meta, fmt.Errorf("cached snapshot for config source %q failed checksum validation", name)
	}
	return data, meta, nil
}

// ReadRemoteCacheForURL reads the cached snapshot only if it belongs to rawURL.
func ReadRemoteCacheForURL(homeDir, name, rawURL string) ([]byte, RemoteMeta, error) {
	data, meta, err := ReadRemoteCache(homeDir, name)
	if err != nil {
		return nil, meta, err
	}
	if !CacheMatchesURL(meta, rawURL) {
		return nil, meta, fmt.Errorf("cached snapshot for config source %q belongs to a different URL; refresh it first", name)
	}
	return data, meta, nil
}

// ReadRemoteMeta reads only the cached metadata for a remote source.
func ReadRemoteMeta(homeDir, name string) (RemoteMeta, bool) {
	var meta RemoteMeta
	buf, err := os.ReadFile(MetaPath(homeDir, name))
	if err != nil {
		return meta, false
	}
	if err := json.Unmarshal(buf, &meta); err != nil {
		return RemoteMeta{}, false
	}
	return meta, true
}

// WriteRemoteCache writes the remote snapshot and metadata with owner-only perms.
func WriteRemoteCache(homeDir, name string, data []byte, meta RemoteMeta) error {
	if err := writeFileAtomic(SnapshotPath(homeDir, name), data, 0o600); err != nil {
		return err
	}
	return writeRemoteMeta(homeDir, name, meta)
}

// UpdateRemoteCheck preserves an identical snapshot while updating validators
// and check times. Repair missing or damaged cache data from the verified bytes.
func UpdateRemoteCheck(homeDir, name string, data []byte, meta RemoteMeta) error {
	if _, old, err := ReadRemoteCache(homeDir, name); err != nil || old.SHA256 != meta.SHA256 {
		return WriteRemoteCache(homeDir, name, data, meta)
	}
	return writeRemoteMeta(homeDir, name, meta)
}

func writeRemoteMeta(homeDir, name string, meta RemoteMeta) error {
	metaBuf, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(MetaPath(homeDir, name), metaBuf, 0o600)
}

// ReadLocal reads a local config source.
func ReadLocal(homeDir string, src config.ConfigSource) ([]byte, error) {
	path := config.ResolveSourcePath(homeDir, src.Path)
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("local config source %q is empty", src.Name)
	}
	return data, nil
}

// WriteLocal atomically writes a local config source after path safety checks.
func WriteLocal(homeDir string, src config.ConfigSource, data []byte) error {
	if src.Type != config.ConfigSourceLocal {
		return fmt.Errorf("config source %q is not local", src.Name)
	}
	if len(data) == 0 {
		return fmt.Errorf("local config source %q is empty", src.Name)
	}
	resolved := config.ResolveSourcePath(homeDir, src.Path)
	if !C.Path.IsSafePath(resolved) {
		return fmt.Errorf("config source %q: %w", src.Name, C.Path.ErrNotSafePath(resolved))
	}
	return writeFileAtomic(resolved, data, 0o600)
}

// RenameCache moves a source's cached snapshot and metadata to a new name.
// It is a no-op when the source has no cached snapshot yet.
func RenameCache(homeDir, oldName, newName string) error {
	if oldName == newName {
		return nil
	}
	data, meta, err := ReadRemoteCache(homeDir, oldName)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// Clean up metadata or snapshot left behind by a partially removed cache.
			_ = DeleteRemoteCache(homeDir, oldName)
			return nil
		}
		return err
	}
	meta.Name = newName
	if err := WriteRemoteCache(homeDir, newName, data, meta); err != nil {
		return err
	}
	return DeleteRemoteCache(homeDir, oldName)
}

// FetchRemote downloads a remote full Clash YAML config. It does not modify the
// cache; callers decide whether to persist the snapshot after validation.
func FetchRemote(ctx context.Context, homeDir string, src config.ConfigSource) (*FetchResult, error) {
	return fetchRemote(ctx, homeDir, src, true)
}

// FetchRemoteFresh skips validators from a previous definition (e.g. different
// authentication headers at the same URL) without deleting its good cache.
func FetchRemoteFresh(ctx context.Context, homeDir string, src config.ConfigSource) (*FetchResult, error) {
	return fetchRemote(ctx, homeDir, src, false)
}

func fetchRemote(ctx context.Context, homeDir string, src config.ConfigSource, conditional bool) (*FetchResult, error) {
	if src.Type != config.ConfigSourceRemote {
		return nil, fmt.Errorf("config source %q is not remote", src.Name)
	}
	cachedMeta, _ := ReadRemoteMeta(homeDir, src.Name)
	if !conditional || !CacheMatchesURL(cachedMeta, src.URL) {
		// Conditional request metadata (ETag/Last-Modified/hash) belongs to a
		// previous URL; a changed URL must be fetched fresh.
		cachedMeta = RemoteMeta{}
	}
	header := http.Header{}
	for k, v := range src.Header {
		header.Set(k, v)
	}
	conditionalRequest := false
	if cachedMeta.ETag != "" {
		header.Set("If-None-Match", cachedMeta.ETag)
		conditionalRequest = true
	}
	if cachedMeta.LastModified != "" {
		header.Set("If-Modified-Since", cachedMeta.LastModified)
		conditionalRequest = true
	}

	reqCtx, cancel := context.WithTimeout(ctx, src.SourceTimeout())
	defer cancel()
	var transportDialer C.Dialer = dialer.NewDialer()
	if strings.TrimSpace(src.Proxy) != "" {
		transportDialer = proxydialer.NewByName(strings.TrimSpace(src.Proxy), tunnel.Tunnel)
	}
	resp, err := mihomoHttp.HttpRequest(reqCtx, src.URL, http.MethodGet, header, nil, mihomoHttp.WithDialer(transportDialer))
	if err != nil {
		return nil, fmt.Errorf("fetch remote config source %q: %s", src.Name, sanitizeError(err, src.URL))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotModified {
		if !conditionalRequest {
			return nil, fmt.Errorf("remote config source %q returned an unsolicited 304 response", src.Name)
		}
		data, meta, cacheErr := ReadRemoteCacheForURL(homeDir, src.Name, src.URL)
		if cacheErr != nil {
			return nil, fmt.Errorf("remote config source %q returned 304 but cache is unavailable: %w", src.Name, cacheErr)
		}
		meta.CheckedAt = time.Now()
		return &FetchResult{Data: data, Meta: meta, Changed: false, NotModify: true}, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("fetch remote config source %q: %s", src.Name, resp.Status)
	}

	limit := src.SourceSizeLimit()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("fetch remote config source %q: %w", src.Name, err)
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("remote config source %q exceeds size limit (%d bytes)", src.Name, limit)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("remote config source %q returned an empty config", src.Name)
	}

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	now := time.Now()
	meta := RemoteMeta{
		Name:                 src.Name,
		SourceType:           CacheSourceRemote,
		URLHash:              URLHash(src.URL),
		UpdatedAt:            now,
		CheckedAt:            now,
		ETag:                 resp.Header.Get("ETag"),
		LastModified:         resp.Header.Get("Last-Modified"),
		Size:                 len(data),
		SHA256:               hash,
		SubscriptionUserInfo: resp.Header.Get("Subscription-Userinfo"),
	}
	changed := hash != cachedMeta.SHA256
	if !changed && !cachedMeta.UpdatedAt.IsZero() {
		meta.UpdatedAt = cachedMeta.UpdatedAt
	}
	if changed {
		// ETag may be empty; update only when new content arrives.
	}
	return &FetchResult{Data: data, Meta: meta, Changed: changed}, nil
}

// CacheLocal copies a local source's content into the same snapshot cache used
// for remote sources, so source status can show last load time/size.
func WriteSourceState(homeDir, name string, data []byte) error {
	sum := sha256.Sum256(data)
	now := time.Now()
	meta := RemoteMeta{
		Name:       name,
		SourceType: CacheSourceLocal,
		UpdatedAt:  now,
		CheckedAt:  now,
		Size:       len(data),
		SHA256:     hex.EncodeToString(sum[:]),
	}
	return WriteRemoteCache(homeDir, name, data, meta)
}

// DeleteRemoteCache removes cached snapshot and metadata for a source.
func DeleteRemoteCache(homeDir, name string) error {
	var errs []error
	for _, p := range []string{SnapshotPath(homeDir, name), MetaPath(homeDir, name)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// ContentSHA256 returns the lowercase hexadecimal SHA-256 digest of data.
func ContentSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// MaskURL masks query values and userinfo in a subscription URL for logging.
func MaskURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid-url>"
	}
	if u.RawQuery != "" {
		u.RawQuery = "***"
	}
	if u.User != nil {
		u.User = nil
	}
	return u.String()
}

// sanitizeError removes sensitive URL query/userinfo from errors.
func sanitizeError(err error, rawURL string) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if rawURL != "" {
		masked := MaskURL(rawURL)
		msg = strings.ReplaceAll(msg, rawURL, masked)
		if u, parseErr := url.Parse(rawURL); parseErr == nil {
			// Also replace the URL as re-serialized by net/http (userinfo may be stripped).
			msg = strings.ReplaceAll(msg, u.String(), masked)
		}
	}
	return msg
}
