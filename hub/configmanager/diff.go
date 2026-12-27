package configmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
)

const diffSampleLimit = 20

// DiffRequest identifies the candidate configuration to compare against the
// currently running effective configuration.
type DiffRequest struct {
	Payload string `json:"payload"`
	Path    string `json:"path"`
	Source  string `json:"source"`
}

// FieldChange describes one changed field between two configs.
type FieldChange struct {
	Field string `json:"field"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// SectionDiff summarizes scalar/structured field changes in a section.
type SectionDiff struct {
	Changed bool          `json:"changed"`
	Fields  []FieldChange `json:"fields"`
}

// ModeDiff describes a runtime mode change.
type ModeDiff struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Changed bool   `json:"changed"`
}

// NamedListDiff summarizes added/removed/changed items in a named collection.
type NamedListDiff struct {
	FromCount    int      `json:"fromCount"`
	ToCount      int      `json:"toCount"`
	AddedCount   int      `json:"addedCount"`
	RemovedCount int      `json:"removedCount"`
	ChangedCount int      `json:"changedCount"`
	Added        []string `json:"added,omitempty"`
	Removed      []string `json:"removed,omitempty"`
	Changed      []string `json:"changed,omitempty"`
	Reordered    bool     `json:"reordered,omitempty"`
}

func (d NamedListDiff) hasChanges() bool {
	return d.FromCount != d.ToCount || d.AddedCount > 0 || d.RemovedCount > 0 ||
		d.ChangedCount > 0 || d.Reordered
}

// ProviderDiff summarizes provider map changes.
type ProviderDiff struct {
	ProxyProviders NamedListDiff `json:"proxyProviders"`
	RuleProviders  NamedListDiff `json:"ruleProviders"`
}

// DiffCandidate describes the candidate config used for a diff.
type DiffCandidate struct {
	Kind      string     `json:"kind"`
	Name      string     `json:"name,omitempty"`
	Type      string     `json:"type,omitempty"`
	Path      string     `json:"path,omitempty"`
	FromCache bool       `json:"fromCache,omitempty"`
	UpdatedAt *time.Time `json:"updatedAt,omitempty"`
	SHA256    string     `json:"sha256,omitempty"`
}

// ConfigDiff is the API response for POST /configs/diff.
type ConfigDiff struct {
	Changed     bool           `json:"changed"`
	Mode        ModeDiff       `json:"mode"`
	Ports       SectionDiff    `json:"ports"`
	Tun         SectionDiff    `json:"tun"`
	DNS         SectionDiff    `json:"dns"`
	Proxies     NamedListDiff  `json:"proxies"`
	ProxyGroups NamedListDiff  `json:"proxyGroups"`
	Rules       NamedListDiff  `json:"rules"`
	Providers   ProviderDiff   `json:"providers"`
	Candidate   *DiffCandidate `json:"candidate,omitempty"`
}

func canonicalJSON(value any) string {
	buf, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%#v", value)
	}
	return string(buf)
}

func isEmptyDiffValue(value any) bool {
	if value == nil {
		return true
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice, reflect.Map:
		return rv.IsNil() || rv.Len() == 0
	case reflect.Ptr, reflect.Interface:
		return rv.IsNil()
	default:
		return false
	}
}

func valuesEqual(a, b any) bool {
	if isEmptyDiffValue(a) && isEmptyDiffValue(b) {
		return true
	}
	ab, aerr := json.Marshal(a)
	bb, berr := json.Marshal(b)
	if aerr != nil || berr != nil {
		return fmt.Sprintf("%#v", a) == fmt.Sprintf("%#v", b)
	}
	return bytes.Equal(ab, bb)
}

func sectionFromPairs(pairs []struct {
	field string
	from  any
	to    any
}) SectionDiff {
	fields := make([]FieldChange, 0)
	for _, pair := range pairs {
		if !valuesEqual(pair.from, pair.to) {
			fields = append(fields, FieldChange{Field: pair.field, From: pair.from, To: pair.to})
		}
	}
	return SectionDiff{Changed: len(fields) > 0, Fields: fields}
}

func namedMapsFromList(list []map[string]any) ([]string, map[string]string) {
	names := make([]string, 0, len(list))
	values := make(map[string]string, len(list))
	for index, item := range list {
		name, _ := item["name"].(string)
		if name == "" {
			name = fmt.Sprintf("#%d", index+1)
		}
		names = append(names, name)
		values[name] = canonicalJSON(item)
	}
	return names, values
}

func diffNamedMaps(fromList, toList []map[string]any) NamedListDiff {
	fromNames, fromValues := namedMapsFromList(fromList)
	toNames, toValues := namedMapsFromList(toList)
	diff := NamedListDiff{FromCount: len(fromList), ToCount: len(toList)}
	seenAdded := map[string]bool{}
	for _, name := range toNames {
		if _, exists := fromValues[name]; !exists {
			if !seenAdded[name] {
				seenAdded[name] = true
				diff.AddedCount++
				if len(diff.Added) < diffSampleLimit {
					diff.Added = append(diff.Added, name)
				}
			}
			continue
		}
		if fromValues[name] != toValues[name] {
			diff.ChangedCount++
			if len(diff.Changed) < diffSampleLimit {
				diff.Changed = append(diff.Changed, name)
			}
		}
	}
	seenRemoved := map[string]bool{}
	for _, name := range fromNames {
		if _, exists := toValues[name]; !exists {
			if !seenRemoved[name] {
				seenRemoved[name] = true
				diff.RemovedCount++
				if len(diff.Removed) < diffSampleLimit {
					diff.Removed = append(diff.Removed, name)
				}
			}
		}
	}
	return diff
}

func diffConfigMaps(fromMap, toMap map[string]map[string]any) NamedListDiff {
	fromKeys := make([]string, 0, len(fromMap))
	for key := range fromMap {
		fromKeys = append(fromKeys, key)
	}
	sort.Strings(fromKeys)
	toKeys := make([]string, 0, len(toMap))
	for key := range toMap {
		toKeys = append(toKeys, key)
	}
	sort.Strings(toKeys)
	diff := NamedListDiff{FromCount: len(fromMap), ToCount: len(toMap)}
	for _, key := range toKeys {
		fromValue, exists := fromMap[key]
		if !exists {
			diff.AddedCount++
			if len(diff.Added) < diffSampleLimit {
				diff.Added = append(diff.Added, key)
			}
			continue
		}
		if canonicalJSON(fromValue) != canonicalJSON(toMap[key]) {
			diff.ChangedCount++
			if len(diff.Changed) < diffSampleLimit {
				diff.Changed = append(diff.Changed, key)
			}
		}
	}
	for _, key := range fromKeys {
		if _, exists := toMap[key]; !exists {
			diff.RemovedCount++
			if len(diff.Removed) < diffSampleLimit {
				diff.Removed = append(diff.Removed, key)
			}
		}
	}
	return diff
}

func diffRules(fromRules, toRules []string) NamedListDiff {
	diff := NamedListDiff{FromCount: len(fromRules), ToCount: len(toRules)}
	fromCounts := make(map[string]int, len(fromRules))
	toCounts := make(map[string]int, len(toRules))
	for _, rule := range fromRules {
		fromCounts[rule]++
	}
	for _, rule := range toRules {
		toCounts[rule]++
	}
	for _, rule := range toRules {
		if fromCounts[rule] > 0 {
			fromCounts[rule]--
			continue
		}
		diff.AddedCount++
		if len(diff.Added) < diffSampleLimit {
			diff.Added = append(diff.Added, rule)
		}
	}
	for _, rule := range fromRules {
		if toCounts[rule] > 0 {
			toCounts[rule]--
			continue
		}
		diff.RemovedCount++
		if len(diff.Removed) < diffSampleLimit {
			diff.Removed = append(diff.Removed, rule)
		}
	}
	if diff.AddedCount == 0 && diff.RemovedCount == 0 && len(fromRules) == len(toRules) {
		for i := range fromRules {
			if fromRules[i] != toRules[i] {
				diff.Reordered = true
				break
			}
		}
	}
	return diff
}

func buildConfigDiff(from, to *config.RawConfig) *ConfigDiff {
	diff := &ConfigDiff{}
	fromMode := from.Mode.String()
	toMode := to.Mode.String()
	diff.Mode = ModeDiff{From: fromMode, To: toMode, Changed: fromMode != toMode}

	diff.Ports = sectionFromPairs([]struct {
		field string
		from  any
		to    any
	}{
		{"port", from.Port, to.Port},
		{"socks-port", from.SocksPort, to.SocksPort},
		{"redir-port", from.RedirPort, to.RedirPort},
		{"tproxy-port", from.TProxyPort, to.TProxyPort},
		{"mixed-port", from.MixedPort, to.MixedPort},
	})

	diff.Tun = sectionFromPairs([]struct {
		field string
		from  any
		to    any
	}{
		{"enable", from.Tun.Enable, to.Tun.Enable},
		{"device", from.Tun.Device, to.Tun.Device},
		{"stack", from.Tun.Stack, to.Tun.Stack},
		{"dns-mode", from.Tun.DNSMode, to.Tun.DNSMode},
		{"dns-hijack", from.Tun.DNSHijack, to.Tun.DNSHijack},
		{"auto-route", from.Tun.AutoRoute, to.Tun.AutoRoute},
		{"auto-detect-interface", from.Tun.AutoDetectInterface, to.Tun.AutoDetectInterface},
		{"strict-route", from.Tun.StrictRoute, to.Tun.StrictRoute},
		{"auto-redirect", from.Tun.AutoRedirect, to.Tun.AutoRedirect},
		{"mtu", from.Tun.MTU, to.Tun.MTU},
		{"inet6-address", from.Tun.Inet6Address, to.Tun.Inet6Address},
		{"route-address", from.Tun.RouteAddress, to.Tun.RouteAddress},
		{"route-exclude-address", from.Tun.RouteExcludeAddress, to.Tun.RouteExcludeAddress},
	})

	diff.DNS = sectionFromPairs([]struct {
		field string
		from  any
		to    any
	}{
		{"enable", from.DNS.Enable, to.DNS.Enable},
		{"enhanced-mode", from.DNS.EnhancedMode, to.DNS.EnhancedMode},
		{"nameserver", from.DNS.NameServer, to.DNS.NameServer},
		{"fallback", from.DNS.Fallback, to.DNS.Fallback},
		{"default-nameserver", from.DNS.DefaultNameserver, to.DNS.DefaultNameserver},
		{"nameserver-policy", from.DNS.NameServerPolicy, to.DNS.NameServerPolicy},
		{"proxy-server-nameserver", from.DNS.ProxyServerNameserver, to.DNS.ProxyServerNameserver},
		{"direct-nameserver", from.DNS.DirectNameServer, to.DNS.DirectNameServer},
		{"fake-ip-range", from.DNS.FakeIPRange, to.DNS.FakeIPRange},
		{"fake-ip-range6", from.DNS.FakeIPRange6, to.DNS.FakeIPRange6},
		{"fake-ip-filter", from.DNS.FakeIPFilter, to.DNS.FakeIPFilter},
		{"fake-ip-filter-mode", from.DNS.FakeIPFilterMode, to.DNS.FakeIPFilterMode},
		{"fake-ip-ttl", from.DNS.FakeIPTTL, to.DNS.FakeIPTTL},
		{"listen", from.DNS.Listen, to.DNS.Listen},
		{"cache-algorithm", from.DNS.CacheAlgorithm, to.DNS.CacheAlgorithm},
		{"cache-max-size", from.DNS.CacheMaxSize, to.DNS.CacheMaxSize},
		{"prefer-h3", from.DNS.PreferH3, to.DNS.PreferH3},
		{"ipv6", from.DNS.IPv6, to.DNS.IPv6},
		{"respect-rules", from.DNS.RespectRules, to.DNS.RespectRules},
	})

	diff.Proxies = diffNamedMaps(from.Proxy, to.Proxy)
	diff.ProxyGroups = diffNamedMaps(from.ProxyGroup, to.ProxyGroup)
	diff.Rules = diffRules(from.Rule, to.Rule)
	diff.Providers = ProviderDiff{
		ProxyProviders: diffConfigMaps(from.ProxyProvider, to.ProxyProvider),
		RuleProviders:  diffConfigMaps(from.RuleProvider, to.RuleProvider),
	}

	diff.Changed = diff.Mode.Changed || diff.Ports.Changed || diff.Tun.Changed || diff.DNS.Changed ||
		diff.Proxies.hasChanges() || diff.ProxyGroups.hasChanges() || diff.Rules.hasChanges() ||
		diff.Providers.ProxyProviders.hasChanges() || diff.Providers.RuleProviders.hasChanges()
	return diff
}

// DiffConfig compares candidate config (payload, safe file path, or config
// source) against the currently effective configuration.
func (m *Manager) DiffConfig(ctx context.Context, req DiffRequest) (*ConfigDiff, error) {
	provided := 0
	if req.Payload != "" {
		provided++
	}
	if strings.TrimSpace(req.Path) != "" {
		provided++
	}
	if strings.TrimSpace(req.Source) != "" {
		provided++
	}
	if provided != 1 {
		return nil, errors.New("provide exactly one of payload, path or source")
	}

	var (
		data      []byte
		candidate *DiffCandidate
	)
	switch {
	case req.Payload != "":
		data = []byte(req.Payload)
		candidate = &DiffCandidate{Kind: "payload"}
	case strings.TrimSpace(req.Path) != "":
		path := strings.TrimSpace(req.Path)
		if !filepath.IsAbs(path) {
			return nil, errors.New("path is not an absolute path")
		}
		if !C.Path.IsSafePath(path) {
			return nil, C.Path.ErrNotSafePath(path)
		}
		var err error
		data, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if len(data) == 0 {
			return nil, fmt.Errorf("configuration file %s is empty", path)
		}
		candidate = &DiffCandidate{
			Kind:   "path",
			Name:   filepath.Base(path),
			Path:   path,
			SHA256: configsource.ContentSHA256(data),
		}
	default:
		name := strings.TrimSpace(req.Source)
		src, err := m.sourceConfig(name)
		if err != nil {
			return nil, err
		}
		candidate = &DiffCandidate{Kind: "source", Name: src.Name, Type: src.Type}
		switch src.Type {
		case config.ConfigSourceLocal:
			data, err = configsource.ReadLocal(m.homeDir, *src)
			if err != nil {
				return nil, err
			}
			candidate.Path = config.ResolveSourcePath(m.homeDir, src.Path)
			candidate.SHA256 = configsource.ContentSHA256(data)
		case config.ConfigSourceRemote:
			// Prefer fetching fresh content so switching/reloading a remote source
			// previews the configuration that will actually be applied. Fall back
			// to the last cached snapshot when the fetch fails.
			res, fetchErr := configsource.FetchRemote(ctx, m.homeDir, *src)
			if fetchErr == nil {
				data = res.Data
				if !res.Meta.UpdatedAt.IsZero() {
					updated := res.Meta.UpdatedAt
					candidate.UpdatedAt = &updated
				}
				candidate.SHA256 = res.Meta.SHA256
			} else {
				cached, meta, cacheErr := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL)
				if cacheErr != nil {
					return nil, fmt.Errorf("source has no cached snapshot (%v) and fetch failed: %w", cacheErr, fetchErr)
				}
				data = cached
				candidate.FromCache = true
				if !meta.UpdatedAt.IsZero() {
					updated := meta.UpdatedAt
					candidate.UpdatedAt = &updated
				}
				candidate.SHA256 = meta.SHA256
			}
			if candidate.SHA256 == "" {
				candidate.SHA256 = configsource.ContentSHA256(data)
			}
		default:
			return nil, fmt.Errorf("unsupported config source type %q", src.Type)
		}
	}

	candidateRaw, err := config.UnmarshalRawConfig(data)
	if err != nil {
		return nil, fmt.Errorf("parse candidate config: %w", err)
	}
	if svc := m.Service(); svc != nil {
		svc.ApplyToRaw(candidateRaw)
	}
	currentRaw := m.EffectiveRaw()
	if currentRaw == nil {
		currentRaw = config.DefaultRawConfig()
	}
	diff := buildConfigDiff(currentRaw, candidateRaw)
	diff.Candidate = candidate
	return diff, nil
}
