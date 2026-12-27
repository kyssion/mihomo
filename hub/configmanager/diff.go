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
	LC "github.com/metacubex/mihomo/listener/config"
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
	Changed      bool           `json:"changed"`
	Mode         ModeDiff       `json:"mode"`
	Ports        SectionDiff    `json:"ports"`
	General      SectionDiff    `json:"general"`
	Tun          SectionDiff    `json:"tun"`
	DNS          SectionDiff    `json:"dns"`
	Sniffer      SectionDiff    `json:"sniffer"`
	IPTables     SectionDiff    `json:"iptables"`
	NTP          SectionDiff    `json:"ntp"`
	GeoXUrl      SectionDiff    `json:"geoxUrl"`
	Experimental SectionDiff    `json:"experimental"`
	Profile      SectionDiff    `json:"profile"`
	TuicServer   SectionDiff    `json:"tuicServer"`
	TLS          SectionDiff    `json:"tls"`
	Hosts        NamedListDiff  `json:"hosts"`
	Listeners    NamedListDiff  `json:"listeners"`
	Tunnels      NamedListDiff  `json:"tunnels"`
	SubRules     NamedListDiff  `json:"subRules"`
	Proxies      NamedListDiff  `json:"proxies"`
	ProxyGroups  NamedListDiff  `json:"proxyGroups"`
	Rules        NamedListDiff  `json:"rules"`
	Providers    ProviderDiff   `json:"providers"`
	Candidate    *DiffCandidate `json:"candidate,omitempty"`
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

func structToMap(value any) map[string]any {
	buf, err := json.Marshal(value)
	if err != nil {
		return map[string]any{}
	}
	out := map[string]any{}
	if err := json.Unmarshal(buf, &out); err != nil {
		return map[string]any{}
	}
	return out
}

func isSensitiveDiffField(field string) bool {
	lower := strings.ToLower(field)
	for _, token := range []string{
		"secret", "password", "passwd", "token", "private-key", "authentication",
		"users", "certificate", "client-auth-cert", "custom-certifactes", "ech-key",
		"ss-config", "vmess-config",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func diffDisplayValue(field string, value any) any {
	if value == nil {
		return nil
	}
	if !isSensitiveDiffField(field) {
		return value
	}
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return ""
		}
		return "***"
	case map[string]any:
		if len(typed) == 0 {
			return typed
		}
		return "***"
	case []any:
		if len(typed) == 0 {
			return typed
		}
		return "***"
	default:
		return "***"
	}
}

// sectionFromStructs compares two structs by their JSON representation so new
// fields are covered without maintaining a parallel field list.
func sectionFromStructs(from, to any) SectionDiff {
	fromMap := structToMap(from)
	toMap := structToMap(to)
	keySet := make(map[string]struct{}, len(fromMap)+len(toMap))
	for key := range fromMap {
		keySet[key] = struct{}{}
	}
	for key := range toMap {
		keySet[key] = struct{}{}
	}
	keys := make([]string, 0, len(keySet))
	for key := range keySet {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	fields := make([]FieldChange, 0)
	for _, key := range keys {
		fromValue, fromExists := fromMap[key]
		toValue, toExists := toMap[key]
		if !fromExists {
			fromValue = nil
		}
		if !toExists {
			toValue = nil
		}
		if !valuesEqual(fromValue, toValue) {
			fields = append(fields, FieldChange{
				Field: key,
				From:  diffDisplayValue(key, fromValue),
				To:    diffDisplayValue(key, toValue),
			})
		}
	}
	return SectionDiff{Changed: len(fields) > 0, Fields: fields}
}

func generalDiffMap(raw *config.RawConfig) map[string]any {
	return map[string]any{
		"ss-config":                        raw.ShadowSocksConfig,
		"vmess-config":                     raw.VmessConfig,
		"inbound-tfo":                      raw.InboundTfo,
		"inbound-mptcp":                    raw.InboundMPTCP,
		"authentication":                   raw.Authentication,
		"skip-auth-prefixes":               raw.SkipAuthPrefixes,
		"lan-allowed-ips":                  raw.LanAllowedIPs,
		"lan-disallowed-ips":               raw.LanDisAllowedIPs,
		"allow-lan":                        raw.AllowLan,
		"bind-address":                     raw.BindAddress,
		"unified-delay":                    raw.UnifiedDelay,
		"log-level":                        raw.LogLevel.String(),
		"ipv6":                             raw.IPv6,
		"interface-name":                   raw.Interface,
		"routing-mark":                     raw.RoutingMark,
		"geo-auto-update":                  raw.GeoAutoUpdate,
		"geo-update-interval":              raw.GeoUpdateInterval,
		"geodata-mode":                     raw.GeodataMode,
		"geodata-loader":                   raw.GeodataLoader,
		"geosite-matcher":                  raw.GeositeMatcher,
		"tcp-concurrent":                   raw.TCPConcurrent,
		"find-process-mode":                raw.FindProcessMode,
		"global-client-fingerprint":        raw.GlobalClientFingerprint,
		"global-ua":                        raw.GlobalUA,
		"etag-support":                     raw.ETagSupport,
		"keep-alive-idle":                  raw.KeepAliveIdle,
		"keep-alive-interval":              raw.KeepAliveInterval,
		"disable-keep-alive":               raw.DisableKeepAlive,
		"external-controller":              raw.ExternalController,
		"external-controller-routing-mark": raw.ExternalControllerRoutingMark,
		"external-controller-pipe":         raw.ExternalControllerPipe,
		"external-controller-unix":         raw.ExternalControllerUnix,
		"external-controller-tls":          raw.ExternalControllerTLS,
		"external-controller-cors":         raw.ExternalControllerCors,
		"external-ui":                      raw.ExternalUI,
		"external-ui-url":                  raw.ExternalUIURL,
		"external-ui-name":                 raw.ExternalUIName,
		"external-doh-server":              raw.ExternalDohServer,
		"secret":                           raw.Secret,
		"clash-for-android":                raw.ClashForAndroid,
	}
}

func diffAnyMap(fromMap, toMap map[string]any) NamedListDiff {
	if fromMap == nil {
		fromMap = map[string]any{}
	}
	if toMap == nil {
		toMap = map[string]any{}
	}
	fromKeys := make([]string, 0, len(fromMap))
	for key := range fromMap {
		fromKeys = append(fromKeys, key)
	}
	toKeys := make([]string, 0, len(toMap))
	for key := range toMap {
		toKeys = append(toKeys, key)
	}
	sort.Strings(fromKeys)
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
		if !valuesEqual(fromValue, toMap[key]) {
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

func stringSliceMapToAny(in map[string][]string) map[string]any {
	out := make(map[string]any, len(in))
	for key, values := range in {
		out[key] = values
	}
	return out
}

func tunnelMaps(tunnels []LC.Tunnel) []map[string]any {
	out := make([]map[string]any, 0, len(tunnels))
	for _, tunnel := range tunnels {
		item := structToMap(tunnel)
		name := fmt.Sprintf("%s %s -> %s", strings.Join(tunnel.Network, "/"), tunnel.Address, tunnel.Target)
		item["name"] = name
		out = append(out, item)
	}
	return out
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

	// Compare whole sections by JSON representation so all supported fields,
	// including future additions, are covered by the confirmation diff.
	diff.General = sectionFromStructs(generalDiffMap(from), generalDiffMap(to))
	diff.Tun = sectionFromStructs(from.Tun, to.Tun)
	diff.DNS = sectionFromStructs(from.DNS, to.DNS)
	diff.Sniffer = sectionFromStructs(from.Sniffer, to.Sniffer)
	diff.IPTables = sectionFromStructs(from.IPTables, to.IPTables)
	diff.NTP = sectionFromStructs(from.NTP, to.NTP)
	diff.GeoXUrl = sectionFromStructs(from.GeoXUrl, to.GeoXUrl)
	diff.Experimental = sectionFromStructs(from.Experimental, to.Experimental)
	diff.Profile = sectionFromStructs(from.Profile, to.Profile)
	diff.TuicServer = sectionFromStructs(from.TuicServer, to.TuicServer)
	diff.TLS = sectionFromStructs(from.TLS, to.TLS)

	diff.Hosts = diffAnyMap(from.Hosts, to.Hosts)
	diff.Listeners = diffNamedMaps(from.Listeners, to.Listeners)
	diff.Tunnels = diffNamedMaps(tunnelMaps(from.Tunnels), tunnelMaps(to.Tunnels))
	diff.SubRules = diffAnyMap(stringSliceMapToAny(from.SubRules), stringSliceMapToAny(to.SubRules))
	diff.Proxies = diffNamedMaps(from.Proxy, to.Proxy)
	diff.ProxyGroups = diffNamedMaps(from.ProxyGroup, to.ProxyGroup)
	diff.Rules = diffRules(from.Rule, to.Rule)
	diff.Providers = ProviderDiff{
		ProxyProviders: diffConfigMaps(from.ProxyProvider, to.ProxyProvider),
		RuleProviders:  diffConfigMaps(from.RuleProvider, to.RuleProvider),
	}

	diff.Changed = diff.Mode.Changed || diff.Ports.Changed || diff.General.Changed ||
		diff.Tun.Changed || diff.DNS.Changed || diff.Sniffer.Changed || diff.IPTables.Changed ||
		diff.NTP.Changed || diff.GeoXUrl.Changed || diff.Experimental.Changed ||
		diff.Profile.Changed || diff.TuicServer.Changed || diff.TLS.Changed ||
		diff.Hosts.hasChanges() || diff.Listeners.hasChanges() || diff.Tunnels.hasChanges() ||
		diff.SubRules.hasChanges() || diff.Proxies.hasChanges() || diff.ProxyGroups.hasChanges() ||
		diff.Rules.hasChanges() || diff.Providers.ProxyProviders.hasChanges() ||
		diff.Providers.RuleProviders.hasChanges()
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
