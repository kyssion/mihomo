package configmanager

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"

	"go.yaml.in/yaml/v3"
)

// ProviderConfigInfo describes the raw definition of a proxy/rule provider
// from the active config source.
type ProviderConfigInfo struct {
	Kind       string         `json:"kind"`
	Name       string         `json:"name"`
	Config     map[string]any `json:"config"`
	Editable   bool           `json:"editable"`
	Reason     string         `json:"reason,omitempty"`
	SourceName string         `json:"sourceName,omitempty"`
	SourceType string         `json:"sourceType,omitempty"`
}

func normalizeProviderKind(kind string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "proxy", "proxies", "proxy-provider":
		return "proxy", nil
	case "rule", "rules", "rule-provider":
		return "rule", nil
	default:
		return "", fmt.Errorf("unsupported provider kind %q", kind)
	}
}

func normalizeJSONNumbers(value any) any {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && math.Trunc(typed) == typed {
			return int(typed)
		}
		return typed
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = normalizeJSONNumbers(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for index, item := range typed {
			out[index] = normalizeJSONNumbers(item)
		}
		return out
	default:
		return value
	}
}

func (m *Manager) activeConfigSourceBytes() (name, sourceType string, data []byte, editable bool, reason string, err error) {
	m.mu.RLock()
	svc := m.service
	explicit := m.explicit
	lastBytes := append([]byte(nil), m.lastBytes...)
	m.mu.RUnlock()
	if svc == nil {
		return "", "", nil, false, "", errors.New("service config is not initialized")
	}
	if explicit {
		if len(lastBytes) == 0 {
			return "", "", nil, false, "", errors.New("configuration is not loaded")
		}
		return "cli", "explicit", lastBytes, false, "CLI 显式配置模式不允许在线编辑 Provider 配置", nil
	}
	src, ok := svc.ActiveSource()
	if !ok {
		return "", "", nil, false, "", fmt.Errorf("active config source %q not found", svc.ActiveConfigSource)
	}
	switch src.Type {
	case config.ConfigSourceLocal:
		data, err := configsource.ReadLocal(m.homeDir, *src)
		if err != nil {
			return "", "", nil, false, "", err
		}
		return src.Name, src.Type, data, true, "", nil
	case config.ConfigSourceRemote:
		data, _, err := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL)
		if err != nil {
			return "", "", nil, false, "", err
		}
		return src.Name, src.Type, data, false, "远程配置源为只读缓存快照；请修改订阅源后刷新", nil
	default:
		return "", "", nil, false, "", fmt.Errorf("unsupported config source type %q", src.Type)
	}
}

// GetProviderConfig returns the raw provider definition from the active config
// source and whether it can be edited online.
func (m *Manager) GetProviderConfig(kind, name string) (*ProviderConfigInfo, error) {
	kind, err := normalizeProviderKind(kind)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(name) == "" {
		return nil, errors.New("provider name is required")
	}
	sourceName, sourceType, data, editable, reason, err := m.activeConfigSourceBytes()
	if err != nil {
		return nil, err
	}
	raw, err := config.UnmarshalRawConfig(data)
	if err != nil {
		return nil, err
	}
	var providerConfig map[string]any
	var exists bool
	if kind == "proxy" {
		providerConfig, exists = raw.ProxyProvider[name]
	} else {
		providerConfig, exists = raw.RuleProvider[name]
	}
	if !exists {
		return nil, fmt.Errorf("%s provider %q not found in active config source", kind, name)
	}
	return &ProviderConfigInfo{
		Kind:       kind,
		Name:       name,
		Config:     providerConfig,
		Editable:   editable,
		Reason:     reason,
		SourceName: sourceName,
		SourceType: sourceType,
	}, nil
}

func findYAMLMapValue(mapping *yaml.Node, key string) *yaml.Node {
	if mapping == nil || mapping.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

// UpdateProviderConfig updates a provider definition in the active local config
// source (preserving unrelated YAML content/comments where possible), validates
// and applies the resulting config.
func (m *Manager) UpdateProviderConfig(ctx context.Context, kind, name string, rawConfig map[string]any) (*SourceContent, bool, error) {
	kind, err := normalizeProviderKind(kind)
	if err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(name) == "" {
		return nil, false, errors.New("provider name is required")
	}
	if rawConfig == nil {
		return nil, false, errors.New("provider config is required")
	}
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	m.mu.RLock()
	svc := m.service
	explicit := m.explicit
	m.mu.RUnlock()
	if svc == nil {
		return nil, false, errors.New("service config is not initialized")
	}
	if explicit {
		return nil, false, errors.New("CLI 显式配置模式不允许在线编辑 Provider 配置")
	}
	src, ok := svc.ActiveSource()
	if !ok {
		return nil, false, fmt.Errorf("active config source %q not found", svc.ActiveConfigSource)
	}
	if src.Type != config.ConfigSourceLocal {
		return nil, false, fmt.Errorf("config source %q is %s and read-only; only the active local source can edit provider config", src.Name, src.Type)
	}
	resolved := config.ResolveSourcePath(m.homeDir, src.Path)
	if !C.Path.IsSafePath(resolved) {
		return nil, false, C.Path.ErrNotSafePath(resolved)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, false, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, false, fmt.Errorf("decode config source YAML: %w", err)
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, false, errors.New("config source root must be a YAML mapping")
	}
	root := doc.Content[0]
	sectionKey := "proxy-providers"
	if kind == "rule" {
		sectionKey = "rule-providers"
	}
	section := findYAMLMapValue(root, sectionKey)
	if section == nil {
		return nil, false, fmt.Errorf("%s section not found in config source", sectionKey)
	}
	if section.Kind != yaml.MappingNode {
		return nil, false, fmt.Errorf("%s must be a YAML mapping", sectionKey)
	}
	valueNode := findYAMLMapValue(section, name)
	if valueNode == nil {
		return nil, false, fmt.Errorf("%s provider %q not found in config source", kind, name)
	}
	normalized := normalizeJSONNumbers(rawConfig)
	encoded := &yaml.Node{}
	if err := encoded.Encode(normalized); err != nil {
		return nil, false, fmt.Errorf("encode provider config: %w", err)
	}
	encoded.HeadComment = valueNode.HeadComment
	encoded.LineComment = valueNode.LineComment
	encoded.FootComment = valueNode.FootComment
	*valueNode = *encoded

	out, err := yaml.Marshal(&doc)
	if err != nil {
		return nil, false, fmt.Errorf("encode config source YAML: %w", err)
	}
	return m.writeSourceLocked(ctx, src.Name, string(out), true, "")
}
