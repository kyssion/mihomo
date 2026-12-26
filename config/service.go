package config

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metacubex/mihomo/common/yaml"
	C "github.com/metacubex/mihomo/constant"
)

const (
	ConfigSourceLocal  = "local"
	ConfigSourceRemote = "remote"

	defaultSourceTimeout   = 20
	defaultSourceSizeLimit = 8 * 1024 * 1024
)

// ConfigSource describes where the Clash YAML configuration comes from.
// Local sources read a local file, remote sources download a complete Clash
// configuration YAML from an HTTP(S) subscription URL.
type ConfigSource struct {
	Name      string            `yaml:"name" json:"name"`
	Type      string            `yaml:"type" json:"type"` // local or remote
	Path      string            `yaml:"path,omitempty" json:"path,omitempty"`
	URL       string            `yaml:"url,omitempty" json:"url,omitempty"`
	Interval  int               `yaml:"interval,omitempty" json:"interval,omitempty"`     // seconds, 0 disables auto refresh
	Timeout   int               `yaml:"timeout,omitempty" json:"timeout,omitempty"`       // seconds
	SizeLimit int64             `yaml:"size-limit,omitempty" json:"size-limit,omitempty"` // bytes
	Proxy     string            `yaml:"proxy,omitempty" json:"proxy,omitempty"`           // proxy/dialer name for fetching
	Header    map[string]string `yaml:"header,omitempty" json:"header,omitempty"`
}

// ServiceConfig holds core/service-owned configuration. It is always loaded
// from the local service.yaml and is never overridden by a remote Clash YAML.
type ServiceConfig struct {
	// Control plane and frontend hosting settings (always local-owned).
	ExternalController            string  `yaml:"external-controller" json:"external-controller"`
	ExternalControllerRoutingMark int     `yaml:"external-controller-routing-mark" json:"external-controller-routing-mark"`
	ExternalControllerPipe        string  `yaml:"external-controller-pipe" json:"external-controller-pipe"`
	ExternalControllerUnix        string  `yaml:"external-controller-unix" json:"external-controller-unix"`
	ExternalControllerTLS         string  `yaml:"external-controller-tls" json:"external-controller-tls"`
	ExternalControllerCors        RawCors `yaml:"external-controller-cors" json:"external-controller-cors"`
	ExternalUI                    string  `yaml:"external-ui" json:"external-ui"`
	ExternalUIURL                 string  `yaml:"external-ui-url" json:"external-ui-url"`
	ExternalUIName                string  `yaml:"external-ui-name" json:"external-ui-name"`
	ExternalDohServer             string  `yaml:"external-doh-server" json:"external-doh-server"`
	Secret                        string  `yaml:"secret" json:"secret"`
	TLS                           RawTLS  `yaml:"tls" json:"tls"`

	// Optional local overrides for host-level / inbound settings.
	// When omitted (nil), the value from the active Clash YAML is used.
	Tun               *RawTun             `yaml:"tun,omitempty" json:"tun,omitempty"`
	IPTables          *RawIPTables        `yaml:"iptables,omitempty" json:"iptables,omitempty"`
	Listeners         *[]map[string]any   `yaml:"listeners,omitempty" json:"listeners,omitempty"`
	TuicServer        *RawTuicServer      `yaml:"tuic-server,omitempty" json:"tuic-server,omitempty"`
	Port              *int                `yaml:"port,omitempty" json:"port,omitempty"`
	SocksPort         *int                `yaml:"socks-port,omitempty" json:"socks-port,omitempty"`
	RedirPort         *int                `yaml:"redir-port,omitempty" json:"redir-port,omitempty"`
	TProxyPort        *int                `yaml:"tproxy-port,omitempty" json:"tproxy-port,omitempty"`
	MixedPort         *int                `yaml:"mixed-port,omitempty" json:"mixed-port,omitempty"`
	ShadowSocksConfig *string             `yaml:"ss-config,omitempty" json:"ss-config,omitempty"`
	VmessConfig       *string             `yaml:"vmess-config,omitempty" json:"vmess-config,omitempty"`
	InboundTfo        *bool               `yaml:"inbound-tfo,omitempty" json:"inbound-tfo,omitempty"`
	InboundMPTCP      *bool               `yaml:"inbound-mptcp,omitempty" json:"inbound-mptcp,omitempty"`
	Authentication    *[]string           `yaml:"authentication,omitempty" json:"authentication,omitempty"`
	SkipAuthPrefixes  *[]netip.Prefix     `yaml:"skip-auth-prefixes,omitempty" json:"skip-auth-prefixes,omitempty"`
	LanAllowedIPs     *[]netip.Prefix     `yaml:"lan-allowed-ips,omitempty" json:"lan-allowed-ips,omitempty"`
	LanDisAllowedIPs  *[]netip.Prefix     `yaml:"lan-disallowed-ips,omitempty" json:"lan-disallowed-ips,omitempty"`
	AllowLan          *bool               `yaml:"allow-lan,omitempty" json:"allow-lan,omitempty"`
	BindAddress       *string             `yaml:"bind-address,omitempty" json:"bind-address,omitempty"`
	Profile           *RawProfile         `yaml:"profile,omitempty" json:"profile,omitempty"`
	GeoXUrl           *RawGeoXUrl         `yaml:"geox-url,omitempty" json:"geox-url,omitempty"`
	Experimental      *RawExperimental    `yaml:"experimental,omitempty" json:"experimental,omitempty"`
	NTP               *RawNTP             `yaml:"ntp,omitempty" json:"ntp,omitempty"`
	ClashForAndroid   *RawClashForAndroid `yaml:"clash-for-android,omitempty" json:"clash-for-android,omitempty"`

	// Config source management.
	ConfigSources      []ConfigSource `yaml:"config-sources" json:"config-sources"`
	ActiveConfigSource string         `yaml:"active-config-source" json:"active-config-source"`
}

// DefaultServiceConfig returns the built-in service configuration defaults.
func DefaultServiceConfig() *ServiceConfig {
	defaults := DefaultRawConfig()
	return &ServiceConfig{
		ExternalControllerCors: defaults.ExternalControllerCors,
		ExternalUIURL:          defaults.ExternalUIURL,
		ActiveConfigSource:     ConfigSourceLocal,
	}
}

// LoadServiceConfig loads service.yaml. It returns os.ErrNotExist wrapped in
// the usual way when the file does not exist.
func LoadServiceConfig(path string) (*ServiceConfig, error) {
	buf, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	svc := DefaultServiceConfig()
	if err := yaml.Unmarshal(buf, svc); err != nil {
		return nil, fmt.Errorf("decode service config: %w", err)
	}
	return svc, nil
}

// SaveServiceConfig atomically writes service.yaml with owner-only permissions.
func SaveServiceConfig(path string, svc *ServiceConfig) error {
	if svc == nil {
		return errors.New("nil service config")
	}
	buf, err := yaml.Marshal(svc)
	if err != nil {
		return fmt.Errorf("encode service config: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".service.yaml-*")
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
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(buf); err != nil {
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
	return os.Chmod(path, 0o600)
}

// PortablePath converts an absolute path inside homeDir to a path relative to
// homeDir, so configs remain usable when the home directory moves.
func PortablePath(homeDir, path string) string {
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		return path
	}
	rel, err := filepath.Rel(homeDir, path)
	if err == nil && rel != "." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".." {
		return rel
	}
	return path
}

// ResolveSourcePath resolves a local config source path against homeDir.
func ResolveSourcePath(homeDir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(homeDir, path)
}

// ExtractServiceConfig derives a service config from a local Clash config.
func ExtractServiceConfig(raw *RawConfig, homeDir, localPath string) *ServiceConfig {
	svc := DefaultServiceConfig()
	if raw != nil {
		svc.ExternalController = raw.ExternalController
		svc.ExternalControllerRoutingMark = raw.ExternalControllerRoutingMark
		svc.ExternalControllerPipe = raw.ExternalControllerPipe
		svc.ExternalControllerUnix = raw.ExternalControllerUnix
		svc.ExternalControllerTLS = raw.ExternalControllerTLS
		svc.ExternalControllerCors = raw.ExternalControllerCors
		svc.ExternalUI = raw.ExternalUI
		svc.ExternalUIURL = raw.ExternalUIURL
		svc.ExternalUIName = raw.ExternalUIName
		svc.ExternalDohServer = raw.ExternalDohServer
		svc.Secret = raw.Secret
		svc.TLS = raw.TLS
	}
	if localPath != "" {
		localPath = PortablePath(homeDir, localPath)
	}
	svc.ConfigSources = []ConfigSource{{
		Name: "local",
		Type: ConfigSourceLocal,
		Path: localPath,
	}}
	svc.ActiveConfigSource = "local"
	return svc
}

// ApplyToRaw overlays service-owned fields onto a parsed Clash RawConfig.
func (svc *ServiceConfig) ApplyToRaw(raw *RawConfig) {
	if svc == nil || raw == nil {
		return
	}
	raw.ExternalController = svc.ExternalController
	raw.ExternalControllerRoutingMark = svc.ExternalControllerRoutingMark
	raw.ExternalControllerPipe = svc.ExternalControllerPipe
	raw.ExternalControllerUnix = svc.ExternalControllerUnix
	raw.ExternalControllerTLS = svc.ExternalControllerTLS
	raw.ExternalControllerCors = svc.ExternalControllerCors
	raw.ExternalUI = svc.ExternalUI
	raw.ExternalUIURL = svc.ExternalUIURL
	raw.ExternalUIName = svc.ExternalUIName
	raw.ExternalDohServer = svc.ExternalDohServer
	raw.Secret = svc.Secret
	raw.TLS = svc.TLS

	if svc.Tun != nil {
		raw.Tun = *svc.Tun
	}
	if svc.IPTables != nil {
		raw.IPTables = *svc.IPTables
	}
	if svc.Listeners != nil {
		raw.Listeners = *svc.Listeners
	}
	if svc.TuicServer != nil {
		raw.TuicServer = *svc.TuicServer
	}
	if svc.Port != nil {
		raw.Port = *svc.Port
	}
	if svc.SocksPort != nil {
		raw.SocksPort = *svc.SocksPort
	}
	if svc.RedirPort != nil {
		raw.RedirPort = *svc.RedirPort
	}
	if svc.TProxyPort != nil {
		raw.TProxyPort = *svc.TProxyPort
	}
	if svc.MixedPort != nil {
		raw.MixedPort = *svc.MixedPort
	}
	if svc.ShadowSocksConfig != nil {
		raw.ShadowSocksConfig = *svc.ShadowSocksConfig
	}
	if svc.VmessConfig != nil {
		raw.VmessConfig = *svc.VmessConfig
	}
	if svc.InboundTfo != nil {
		raw.InboundTfo = *svc.InboundTfo
	}
	if svc.InboundMPTCP != nil {
		raw.InboundMPTCP = *svc.InboundMPTCP
	}
	if svc.Authentication != nil {
		raw.Authentication = *svc.Authentication
	}
	if svc.SkipAuthPrefixes != nil {
		raw.SkipAuthPrefixes = *svc.SkipAuthPrefixes
	}
	if svc.LanAllowedIPs != nil {
		raw.LanAllowedIPs = *svc.LanAllowedIPs
	}
	if svc.LanDisAllowedIPs != nil {
		raw.LanDisAllowedIPs = *svc.LanDisAllowedIPs
	}
	if svc.AllowLan != nil {
		raw.AllowLan = *svc.AllowLan
	}
	if svc.BindAddress != nil {
		raw.BindAddress = *svc.BindAddress
	}
	if svc.Profile != nil {
		raw.Profile = *svc.Profile
	}
	if svc.GeoXUrl != nil {
		raw.GeoXUrl = *svc.GeoXUrl
	}
	if svc.Experimental != nil {
		raw.Experimental = *svc.Experimental
	}
	if svc.NTP != nil {
		raw.NTP = *svc.NTP
	}
	if svc.ClashForAndroid != nil {
		raw.ClashForAndroid = *svc.ClashForAndroid
	}
}

// FindSource returns the named config source.
func (svc *ServiceConfig) FindSource(name string) (*ConfigSource, bool) {
	if svc == nil {
		return nil, false
	}
	for i := range svc.ConfigSources {
		if svc.ConfigSources[i].Name == name {
			return &svc.ConfigSources[i], true
		}
	}
	return nil, false
}

// ActiveSource returns the active config source.
func (svc *ServiceConfig) ActiveSource() (*ConfigSource, bool) {
	return svc.FindSource(svc.ActiveConfigSource)
}

// NormalizeAndValidate validates service config and fills defaults.
func (svc *ServiceConfig) NormalizeAndValidate(homeDir, defaultLocalPath string) error {
	if svc == nil {
		return errors.New("nil service config")
	}
	if svc.ExternalUI != "" {
		resolved := C.Path.Resolve(svc.ExternalUI)
		if !C.Path.IsSafePath(resolved) {
			return fmt.Errorf("external-ui: %w", C.Path.ErrNotSafePath(resolved))
		}
	}
	if svc.ExternalUIName != "" && !filepath.IsLocal(svc.ExternalUIName) {
		return fmt.Errorf("external-ui-name is not local: %s", svc.ExternalUIName)
	}
	if len(svc.ConfigSources) == 0 {
		localPath := PortablePath(homeDir, defaultLocalPath)
		svc.ConfigSources = []ConfigSource{{
			Name: "local",
			Type: ConfigSourceLocal,
			Path: localPath,
		}}
	}
	seen := make(map[string]struct{}, len(svc.ConfigSources))
	for i := range svc.ConfigSources {
		src := &svc.ConfigSources[i]
		src.Name = strings.TrimSpace(src.Name)
		src.Type = strings.ToLower(strings.TrimSpace(src.Type))
		if src.Name == "" {
			return fmt.Errorf("config-sources[%d]: missing name", i)
		}
		if _, dup := seen[src.Name]; dup {
			return fmt.Errorf("config-sources[%d]: duplicate name %q", i, src.Name)
		}
		seen[src.Name] = struct{}{}
		switch src.Type {
		case ConfigSourceLocal:
			src.Path = strings.TrimSpace(src.Path)
			if src.Path == "" {
				return fmt.Errorf("config source %q: local path is required", src.Name)
			}
			resolved := ResolveSourcePath(homeDir, src.Path)
			if !C.Path.IsSafePath(resolved) {
				return fmt.Errorf("config source %q: %w", src.Name, C.Path.ErrNotSafePath(resolved))
			}
			src.URL = ""
		case ConfigSourceRemote:
			src.URL = strings.TrimSpace(src.URL)
			if src.URL == "" {
				return fmt.Errorf("config source %q: remote url is required", src.Name)
			}
			u, err := url.Parse(src.URL)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
				return fmt.Errorf("config source %q: invalid remote url", src.Name)
			}
			if src.Interval < 0 {
				return fmt.Errorf("config source %q: interval must be >= 0", src.Name)
			}
			if src.Timeout == 0 {
				src.Timeout = defaultSourceTimeout
			}
			if src.Timeout < 0 {
				return fmt.Errorf("config source %q: timeout must be > 0", src.Name)
			}
			if src.SizeLimit == 0 {
				src.SizeLimit = defaultSourceSizeLimit
			}
			if src.SizeLimit < 0 {
				return fmt.Errorf("config source %q: size-limit must be > 0", src.Name)
			}
			src.Path = ""
		default:
			return fmt.Errorf("config source %q: unsupported type %q (use local or remote)", src.Name, src.Type)
		}
	}
	if svc.ActiveConfigSource == "" {
		if _, ok := seen["local"]; ok {
			svc.ActiveConfigSource = "local"
		} else if len(svc.ConfigSources) > 0 {
			svc.ActiveConfigSource = svc.ConfigSources[0].Name
		}
	}
	if _, ok := seen[svc.ActiveConfigSource]; !ok {
		return fmt.Errorf("active-config-source %q not found", svc.ActiveConfigSource)
	}
	return nil
}

// ParseWithService parses Clash YAML bytes and overlays local service config.
func ParseWithService(buf []byte, svc *ServiceConfig) (*Config, error) {
	rawCfg, err := UnmarshalRawConfig(buf)
	if err != nil {
		return nil, err
	}
	if svc != nil {
		svc.ApplyToRaw(rawCfg)
	}
	return ParseRawConfig(rawCfg)
}

// SourceTimeout returns the effective timeout for a config source.
func (src ConfigSource) SourceTimeout() time.Duration {
	if src.Timeout <= 0 {
		return time.Duration(defaultSourceTimeout) * time.Second
	}
	return time.Duration(src.Timeout) * time.Second
}

// SourceSizeLimit returns the effective size limit for a config source.
func (src ConfigSource) SourceSizeLimit() int64 {
	if src.SizeLimit <= 0 {
		return defaultSourceSizeLimit
	}
	return src.SizeLimit
}

// SourceRefreshInterval returns the auto refresh interval, zero disables it.
func (src ConfigSource) SourceRefreshInterval() time.Duration {
	if src.Type != ConfigSourceRemote || src.Interval <= 0 {
		return 0
	}
	return time.Duration(src.Interval) * time.Second
}
