package configmanager

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/yaml"
	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/log"
)

const ServiceFileName = "service.yaml"

// ErrExplicitMode is returned when an operation would replace the running
// configuration while the process was started with an explicit CLI config.
var ErrExplicitMode = errors.New("CLI explicit config mode cannot switch or refresh the running config source")

// Applier parses and applies a new Clash configuration with service overlay.
type Applier func(clashBytes []byte, svc *config.ServiceConfig) error

// Options configures a Manager.
type Options struct {
	HomeDir          string
	ServicePath      string
	DefaultLocalPath string
	// Explicit means the user supplied -f/-config/stdin. In that case remote
	// config sources are bypassed for the startup config and auto refresh stays off.
	Explicit      bool
	ExplicitBytes []byte
	ExplicitPath  string
	Applier       Applier
}

// SourceErrorEntry records a recent config source refresh/apply failure.
type SourceErrorEntry struct {
	Time  time.Time `json:"time"`
	Error string    `json:"error"`
}

// SourceStatus combines a config source definition with runtime/cache status.
type SourceStatus struct {
	config.ConfigSource
	Active               bool               `json:"active"`
	UpdatedAt            *time.Time         `json:"updatedAt,omitempty"`
	CheckedAt            *time.Time         `json:"checkedAt,omitempty"`
	FromCache            bool               `json:"fromCache"`
	LastError            string             `json:"lastError,omitempty"`
	LastErrorAt          *time.Time         `json:"lastErrorAt,omitempty"`
	LastSuccessAt        *time.Time         `json:"lastSuccessAt,omitempty"`
	ErrorHistory         []SourceErrorEntry `json:"errorHistory,omitempty"`
	NextRefreshAt        *time.Time         `json:"nextRefreshAt,omitempty"`
	Size                 int                `json:"size,omitempty"`
	SHA256               string             `json:"sha256,omitempty"`
	SubscriptionUserInfo string             `json:"subscription-user-info,omitempty"`
}

// Manager owns local service configuration and config source resolution.
type Manager struct {
	mu               sync.RWMutex
	homeDir          string
	servicePath      string
	defaultLocalPath string
	service          *config.ServiceConfig
	serviceFromFile  bool
	explicit         bool
	explicitBytes    []byte
	explicitPath     string
	applier          Applier
	lastErrors       map[string]string
	errorHistory     map[string][]SourceErrorEntry
	lastSuccess      map[string]time.Time
	lastFromCache    map[string]bool
	currentSource    string
	refreshCancel    context.CancelFunc
	nextRefreshAt    time.Time
	refreshWG        sync.WaitGroup
	refreshMu        sync.Mutex
	applyMu          sync.Mutex
	serviceMu        sync.Mutex
	lastBytes        []byte
	lastRaw          *config.RawConfig
}

var (
	currentMu sync.RWMutex
	current   *Manager
)

// SetCurrent registers the process-wide config manager for API handlers.
func SetCurrent(m *Manager) {
	currentMu.Lock()
	current = m
	currentMu.Unlock()
}

// Current returns the process-wide config manager, or nil before startup.
func Current() *Manager {
	currentMu.RLock()
	defer currentMu.RUnlock()
	return current
}

// New creates a Manager and loads/initializes service configuration.
func New(opts Options) (*Manager, error) {
	homeDir := opts.HomeDir
	if homeDir == "" {
		homeDir = C.Path.HomeDir()
	}
	servicePath := opts.ServicePath
	if servicePath == "" {
		servicePath = filepath.Join(homeDir, ServiceFileName)
	}
	defaultLocalPath := opts.DefaultLocalPath
	if defaultLocalPath == "" {
		defaultLocalPath = C.Path.Config()
	}

	m := &Manager{
		homeDir:          homeDir,
		servicePath:      servicePath,
		defaultLocalPath: defaultLocalPath,
		explicit:         opts.Explicit,
		explicitBytes:    append([]byte(nil), opts.ExplicitBytes...),
		explicitPath:     opts.ExplicitPath,
		applier:          opts.Applier,
		lastErrors:       map[string]string{},
		errorHistory:     map[string][]SourceErrorEntry{},
		lastSuccess:      map[string]time.Time{},
		lastFromCache:    map[string]bool{},
	}

	svc, err := config.LoadServiceConfig(servicePath)
	if err == nil {
		if migrateLocalCapabilities(svc, defaultLocalPath) && !opts.Explicit {
			if saveErr := config.SaveServiceConfig(servicePath, svc); saveErr != nil {
				log.Warnln("[ConfigSource] migrate local service capabilities failed: %s", saveErr.Error())
			}
		}
		if err := svc.NormalizeAndValidate(homeDir, defaultLocalPath); err != nil {
			return nil, err
		}
		m.service = svc
		m.serviceFromFile = true
		return m, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	// service.yaml does not exist yet: derive service fields from the local
	// Clash config so existing installations keep their behavior.
	var localBytes []byte
	localPath := defaultLocalPath
	if opts.Explicit {
		if len(opts.ExplicitBytes) > 0 {
			localBytes = opts.ExplicitBytes
		} else if opts.ExplicitPath != "" {
			localPath = opts.ExplicitPath
			localBytes, err = os.ReadFile(localPath)
			if err != nil {
				return nil, err
			}
		}
	}
	if len(localBytes) == 0 {
		localBytes, err = os.ReadFile(defaultLocalPath)
		if err != nil {
			return nil, err
		}
	}
	raw, err := config.UnmarshalRawConfig(localBytes)
	if err != nil {
		return nil, err
	}
	sourcePath := localPath
	if opts.Explicit && opts.ExplicitPath != "" && !C.Path.IsSafePath(opts.ExplicitPath) {
		// Explicit -f configs may live outside homeDir; they are not persisted
		// as config sources, so keep a safe default source entry for the
		// transient service config.
		sourcePath = defaultLocalPath
	}
	svc = config.ExtractServiceConfig(raw, homeDir, sourcePath)
	if err := svc.NormalizeAndValidate(homeDir, defaultLocalPath); err != nil {
		return nil, err
	}
	m.service = svc
	if !opts.Explicit {
		if err := config.SaveServiceConfig(servicePath, svc); err != nil {
			log.Warnln("[ConfigSource] save default service config failed: %s", err.Error())
		} else {
			m.serviceFromFile = true
			log.Infoln("[ConfigSource] created default service config: %s", servicePath)
		}
	}
	return m, nil
}

func migrateLocalCapabilities(svc *config.ServiceConfig, localPath string) bool {
	if svc == nil || localPath == "" {
		return false
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		return false
	}
	raw, err := config.UnmarshalRawConfig(data)
	if err != nil {
		return false
	}
	return svc.PopulateLocalCapabilities(raw, true)
}

// HomeDir returns the data directory.
func (m *Manager) HomeDir() string { return m.homeDir }

// ServicePath returns the path of service.yaml.
func (m *Manager) ServicePath() string { return m.servicePath }

// DefaultLocalPath returns the default local Clash config path.
func (m *Manager) DefaultLocalPath() string { return m.defaultLocalPath }

// IsExplicit returns whether startup used explicit CLI config bytes/path.
func (m *Manager) IsExplicit() bool { return m.explicit }

// SetApplier sets the callback used to apply refreshed configs.
func (m *Manager) SetApplier(fn Applier) {
	m.mu.Lock()
	m.applier = fn
	m.mu.Unlock()
}

// Service returns the current service config. Callers must treat it read-only.
func (m *Manager) Service() *config.ServiceConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.service
}

// EffectiveRaw returns the last applied Clash raw config with the current
// service overlay applied. Callers must treat the result read-only.
func (m *Manager) EffectiveRaw() *config.RawConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lastRaw
}

// SyncEffectiveRaw re-applies the current service overlay onto the last
// resolved Clash bytes so diffs and effective previews match runtime PATCHes.
func (m *Manager) SyncEffectiveRaw() {
	m.mu.RLock()
	data := append([]byte(nil), m.lastBytes...)
	svc := m.service
	m.mu.RUnlock()
	if len(data) == 0 {
		return
	}
	m.rememberResolved(data, svc)
}

func (m *Manager) rememberResolved(data []byte, svc *config.ServiceConfig) {
	if len(data) == 0 {
		return
	}
	raw, err := config.UnmarshalRawConfig(data)
	if err != nil {
		return
	}
	if svc != nil {
		svc.ApplyToRaw(raw)
	}
	m.mu.Lock()
	m.lastBytes = append([]byte(nil), data...)
	m.lastRaw = raw
	m.mu.Unlock()
}

// SetTemporaryConfig records a temporarily applied Clash YAML so effective
// previews, diffs and health diagnostics match the running configuration.
func (m *Manager) SetTemporaryConfig(data []byte) {
	if len(data) == 0 {
		return
	}
	m.mu.RLock()
	svc := m.service
	m.mu.RUnlock()
	m.rememberResolved(data, svc)
}

// ValidateServiceConfig validates candidate service overlays against the last
// resolved active Clash config without touching the persisted service.yaml.
func (m *Manager) ValidateServiceConfig(ctx context.Context, svc *config.ServiceConfig) error {
	if svc == nil {
		return errors.New("nil service config")
	}
	if err := svc.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		return err
	}
	m.mu.RLock()
	data := append([]byte(nil), m.lastBytes...)
	m.mu.RUnlock()
	if len(data) == 0 {
		return errors.New("active configuration is not loaded")
	}
	_, err := config.ParseWithService(data, svc)
	return err
}

// UpdateServiceConfigAndApply validates, persists and optionally applies a
// service config. Unlike UpdateServiceConfig it also rolls back the persisted
// file when applying fails.
func (m *Manager) UpdateServiceConfigAndApply(ctx context.Context, svc *config.ServiceConfig, apply bool) error {
	if svc == nil {
		return errors.New("nil service config")
	}
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	if err := svc.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		return err
	}
	if err := m.ValidateServiceConfig(ctx, svc); err != nil {
		return err
	}
	clone, err := cloneServiceConfig(svc)
	if err != nil {
		return err
	}
	m.mu.RLock()
	oldCopy, oldErr := cloneServiceConfig(m.service)
	oldFromFile := m.serviceFromFile
	m.mu.RUnlock()
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		return err
	}
	m.mu.Lock()
	m.service = clone
	m.serviceFromFile = true
	m.mu.Unlock()
	m.RestartRefresh()
	if !apply {
		return nil
	}
	if err := m.ApplyActive(ctx); err != nil {
		if oldErr == nil && oldCopy != nil {
			if saveErr := config.SaveServiceConfig(m.servicePath, oldCopy); saveErr == nil {
				m.mu.Lock()
				m.service = oldCopy
				m.serviceFromFile = oldFromFile
				m.mu.Unlock()
				m.RestartRefresh()
			} else {
				return fmt.Errorf("service config apply failed: %w (rollback service.yaml failed: %v)", err, saveErr)
			}
		}
		return fmt.Errorf("service config apply failed: %w", err)
	}
	if oldErr == nil && oldCopy != nil && oldCopy.ProxyEnabled != clone.ProxyEnabled {
		if err := executor.SetProxyEnabled(clone.ProxyEnabled); err != nil {
			if saveErr := config.SaveServiceConfig(m.servicePath, oldCopy); saveErr == nil {
				m.mu.Lock()
				m.service = oldCopy
				m.serviceFromFile = oldFromFile
				m.mu.Unlock()
				_ = m.ApplyActive(ctx)
				m.RestartRefresh()
			}
			return fmt.Errorf("service config proxy state failed: %w", err)
		}
	}
	return nil
}

// CloneService returns a defensive copy of service config.
func (m *Manager) CloneService() (*config.ServiceConfig, error) {
	m.mu.RLock()
	svc := m.service
	m.mu.RUnlock()
	return cloneServiceConfig(svc)
}

func cloneServiceConfig(svc *config.ServiceConfig) (*config.ServiceConfig, error) {
	if svc == nil {
		return nil, nil
	}
	buf, err := yaml.Marshal(svc)
	if err != nil {
		return nil, err
	}
	clone := config.DefaultServiceConfig()
	if err := yaml.Unmarshal(buf, clone); err != nil {
		return nil, err
	}
	return clone, nil
}

type remoteCacheSnapshot struct {
	data    []byte
	meta    configsource.RemoteMeta
	existed bool
}

func captureRemoteCache(homeDir, name string) remoteCacheSnapshot {
	data, meta, err := configsource.ReadRemoteCache(homeDir, name)
	if err != nil {
		return remoteCacheSnapshot{}
	}
	return remoteCacheSnapshot{
		data:    append([]byte(nil), data...),
		meta:    meta,
		existed: true,
	}
}

func restoreRemoteCache(homeDir, name string, snapshot remoteCacheSnapshot) {
	if snapshot.existed {
		if err := configsource.WriteRemoteCache(homeDir, name, snapshot.data, snapshot.meta); err != nil {
			log.Warnln("[ConfigSource] restore cache %q failed: %s", name, err.Error())
		}
		return
	}
	if err := configsource.DeleteRemoteCache(homeDir, name); err != nil {
		log.Warnln("[ConfigSource] clean cache %q failed: %s", name, err.Error())
	}
}

// applyWithRemoteCache commits a remote snapshot cache only as part of a
// successful apply, restoring the previous cache if the applier rejects it.
func (m *Manager) applyWithRemoteCache(src *config.ConfigSource, svc *config.ServiceConfig, applier Applier, data []byte, meta configsource.RemoteMeta, commitCache bool) error {
	if applier == nil {
		return errors.New("config applier is not configured")
	}
	var snapshot remoteCacheSnapshot
	if commitCache {
		snapshot = captureRemoteCache(m.homeDir, src.Name)
		if err := configsource.WriteRemoteCache(m.homeDir, src.Name, data, meta); err != nil {
			restoreRemoteCache(m.homeDir, src.Name, snapshot)
			return err
		}
	}
	if err := applier(data, svc); err != nil {
		if commitCache {
			restoreRemoteCache(m.homeDir, src.Name, snapshot)
		}
		return err
	}
	return nil
}

func validateResolvedConfig(data []byte, svc *config.ServiceConfig) error {
	if len(data) == 0 {
		return errors.New("resolved configuration is empty")
	}
	if _, err := config.ParseWithService(data, svc); err != nil {
		return fmt.Errorf("resolved configuration is invalid: %w", err)
	}
	return nil
}

// ResolveActive returns the startup Clash YAML bytes for the active source.
func (m *Manager) ResolveActive() ([]byte, error) {
	if m.explicit {
		svc := m.Service()
		if len(m.explicitBytes) > 0 {
			if err := validateResolvedConfig(m.explicitBytes, svc); err != nil {
				return nil, err
			}
			m.setCurrentSource("local")
			m.rememberResolved(m.explicitBytes, svc)
			return m.explicitBytes, nil
		}
		if m.explicitPath != "" {
			data, err := os.ReadFile(m.explicitPath)
			if err != nil {
				return nil, err
			}
			if err := validateResolvedConfig(data, svc); err != nil {
				return nil, err
			}
			m.setCurrentSource("local")
			m.rememberResolved(data, svc)
			return data, nil
		}
	}

	m.mu.RLock()
	svc := m.service
	m.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("service config is not initialized")
	}
	src, ok := svc.ActiveSource()
	if !ok {
		return nil, fmt.Errorf("active config source %q not found", svc.ActiveConfigSource)
	}

	switch src.Type {
	case config.ConfigSourceLocal:
		data, err := configsource.ReadLocal(m.homeDir, *src)
		if err != nil {
			m.setError(src.Name, err.Error())
			return nil, err
		}
		if err := validateResolvedConfig(data, svc); err != nil {
			m.setError(src.Name, err.Error())
			return nil, err
		}
		_ = configsource.WriteSourceState(m.homeDir, src.Name, data)
		m.clearError(src.Name)
		m.setCurrentSource(src.Name)
		m.rememberResolved(data, svc)
		return data, nil

	case config.ConfigSourceRemote:
		res, err := configsource.FetchRemote(context.Background(), m.homeDir, *src)
		if err == nil {
			if valErr := validateResolvedConfig(res.Data, svc); valErr != nil {
				err = valErr
				m.setError(src.Name, err.Error())
			} else {
				if writeErr := configsource.WriteRemoteCache(m.homeDir, src.Name, res.Data, res.Meta); writeErr != nil {
					log.Warnln("[ConfigSource] cache %q failed: %s", src.Name, writeErr.Error())
				}
				m.clearError(src.Name)
				m.setCurrentSource(src.Name)
				m.rememberResolved(res.Data, svc)
				return res.Data, nil
			}
		}
		// fetch failed or fetched invalid config: fall back to last cached snapshot
		if data, _, cacheErr := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL); cacheErr == nil {
			if valErr := validateResolvedConfig(data, svc); valErr == nil {
				log.Warnln("[ConfigSource] fetch %s failed (%s), using cached snapshot", configsource.MaskURL(src.URL), err.Error())
				m.setError(src.Name, err.Error())
				m.setFromCache(src.Name, true)
				m.setCurrentSource(src.Name)
				m.rememberResolved(data, svc)
				return data, nil
			}
		}
		// no cache: fall back to local source/default local config
		log.Warnln("[ConfigSource] fetch %s failed (%s) and no cached snapshot, falling back to local config", configsource.MaskURL(src.URL), err.Error())
		m.setError(src.Name, err.Error())
		localSource := findLocalSource(svc)
		localPath := m.defaultLocalPath
		if localSource != nil {
			localPath = config.ResolveSourcePath(m.homeDir, localSource.Path)
		}
		data, readErr := os.ReadFile(localPath)
		if readErr != nil {
			return nil, fmt.Errorf("remote source failed (%v) and local fallback failed: %w", err, readErr)
		}
		if valErr := validateResolvedConfig(data, svc); valErr != nil {
			m.setError(src.Name, valErr.Error())
			return nil, fmt.Errorf("remote source failed (%v) and local fallback is invalid: %w", err, valErr)
		}
		// The fallback is a real local file, not the remote cache snapshot.
		m.setFromCache(src.Name, false)
		fallbackName := localSourceName(localSource)
		if fallbackName == "" {
			fallbackName = "local"
		}
		m.setCurrentSource(fallbackName)
		m.rememberResolved(data, svc)
		return data, nil

	default:
		return nil, fmt.Errorf("unsupported config source type %q", src.Type)
	}
}

func findLocalSource(svc *config.ServiceConfig) *config.ConfigSource {
	if svc == nil {
		return nil
	}
	for i := range svc.ConfigSources {
		if svc.ConfigSources[i].Type == config.ConfigSourceLocal {
			return &svc.ConfigSources[i]
		}
	}
	return nil
}

func localSourceName(src *config.ConfigSource) string {
	if src == nil {
		return ""
	}
	return src.Name
}

// Reload reloads service.yaml from disk (if present) and resolves the active
// config source.
func (m *Manager) Reload() (*config.ServiceConfig, []byte, error) {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()

	m.mu.RLock()
	oldService := m.service
	oldFromFile := m.serviceFromFile
	m.mu.RUnlock()

	updated := false
	if data, err := os.ReadFile(m.servicePath); err == nil {
		if err := config.ValidateServiceConfigYAML(data); err != nil {
			return nil, nil, fmt.Errorf("decode service config: %w", err)
		}
		svc := config.DefaultServiceConfig()
		if err := yaml.Unmarshal(data, svc); err != nil {
			return nil, nil, fmt.Errorf("decode service config: %w", err)
		}
		if err := svc.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
			return nil, nil, err
		}
		m.mu.Lock()
		m.service = svc
		m.serviceFromFile = true
		m.mu.Unlock()
		updated = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}

	m.applyMu.Lock()
	data, err := m.ResolveActive()
	m.applyMu.Unlock()
	if err != nil {
		if updated {
			m.mu.Lock()
			m.service = oldService
			m.serviceFromFile = oldFromFile
			m.mu.Unlock()
		}
		return nil, nil, err
	}
	svc := m.Service()
	m.RestartRefresh()
	return svc, data, nil
}

// UpdateServiceConfig validates, persists and applies service config changes.
func (m *Manager) UpdateServiceConfig(ctx context.Context, svc *config.ServiceConfig) error {
	return m.UpdateServiceConfigAndApply(ctx, svc, !m.explicit)
}

// UpdateServiceOverrides mutates local service config overrides and persists
// them to service.yaml.
func (m *Manager) UpdateServiceOverrides(update func(*config.ServiceConfig)) error {
	if update == nil {
		return nil
	}
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.service == nil {
		return errors.New("service config is not initialized")
	}
	clone, err := cloneServiceConfig(m.service)
	if err != nil {
		return err
	}
	update(clone)
	if err := clone.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		return err
	}
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		return err
	}
	m.service = clone
	m.serviceFromFile = true
	return nil
}

// SetProxyEnabled toggles the runtime proxy state and persists the preference
// to service.yaml so restarts keep the same state.
func (m *Manager) SetProxyEnabled(enabled bool) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	wasPaused := executor.ProxyPaused()
	rollbackRuntime := func() {
		_ = executor.SetProxyEnabled(!wasPaused)
	}
	if err := executor.SetProxyEnabled(enabled); err != nil {
		return err
	}
	m.mu.Lock()
	if m.service == nil {
		m.mu.Unlock()
		rollbackRuntime()
		return errors.New("service config is not initialized")
	}
	if m.service.ProxyEnabled == enabled {
		m.mu.Unlock()
		return nil
	}
	clone, err := cloneServiceConfig(m.service)
	if err != nil {
		m.mu.Unlock()
		rollbackRuntime()
		return err
	}
	clone.ProxyEnabled = enabled
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		m.mu.Unlock()
		rollbackRuntime()
		return err
	}
	m.service = clone
	m.serviceFromFile = true
	m.mu.Unlock()
	return nil
}

// ApplyActive resolves the active config source and applies it via applier.
func (m *Manager) ApplyActive(ctx context.Context) error {
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.RLock()
	svc := m.service
	applier := m.applier
	m.mu.RUnlock()
	if svc == nil {
		return errors.New("service config is not initialized")
	}
	if m.explicit {
		var data []byte
		var err error
		if len(m.explicitBytes) > 0 {
			data = append([]byte(nil), m.explicitBytes...)
		} else if m.explicitPath != "" {
			data, err = os.ReadFile(m.explicitPath)
			if err != nil {
				return err
			}
		} else {
			data, err = m.ResolveActive()
			if err != nil {
				return err
			}
		}
		if applier == nil {
			return errors.New("config applier is not configured")
		}
		if err := applier(data, svc); err != nil {
			return err
		}
		m.rememberResolved(data, svc)
		m.setCurrentSource("local")
		return nil
	}
	src, ok := svc.ActiveSource()
	if !ok {
		return fmt.Errorf("active config source %q not found", svc.ActiveConfigSource)
	}
	var data []byte
	var err error
	var commitCache bool
	var meta configsource.RemoteMeta
	var fetchFallbackErr error
	switch src.Type {
	case config.ConfigSourceLocal:
		data, err = configsource.ReadLocal(m.homeDir, *src)
		if err != nil {
			m.setError(src.Name, err.Error())
			return err
		}
	case config.ConfigSourceRemote:
		res, fetchErr := configsource.FetchRemote(ctx, m.homeDir, *src)
		if fetchErr != nil {
			cached, _, cacheErr := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL)
			if cacheErr != nil {
				m.setError(src.Name, fetchErr.Error())
				m.setFromCache(src.Name, false)
				return fetchErr
			}
			data = cached
			fetchFallbackErr = fetchErr
			m.setError(src.Name, fetchErr.Error())
			m.setFromCache(src.Name, true)
		} else {
			data = res.Data
			meta = res.Meta
			commitCache = true
		}
	default:
		return fmt.Errorf("unsupported config source type %q", src.Type)
	}
	if err := m.applyWithRemoteCache(src, svc, applier, data, meta, commitCache); err != nil {
		m.setError(src.Name, err.Error())
		return err
	}
	m.rememberResolved(data, svc)
	// A cached fallback is still a failed remote fetch; keep its error and
	// cache flag visible to health diagnostics until a fetch succeeds.
	if fetchFallbackErr == nil {
		m.clearError(src.Name)
	}
	m.setCurrentSource(src.Name)
	if src.Type == config.ConfigSourceLocal {
		_ = configsource.WriteSourceState(m.homeDir, src.Name, data)
	}
	return nil
}

// RefreshSource fetches/reads the named source and applies it if it is active.
func (m *Manager) RefreshSource(ctx context.Context, name string) error {
	if m.explicit {
		return fmt.Errorf("%w: refresh %q", ErrExplicitMode, name)
	}
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.RLock()
	svc := m.service
	applier := m.applier
	isActive := svc != nil && svc.ActiveConfigSource == name
	m.mu.RUnlock()
	if svc == nil {
		return errors.New("service config is not initialized")
	}
	src, ok := svc.FindSource(name)
	if !ok {
		return fmt.Errorf("config source %q not found", name)
	}
	switch src.Type {
	case config.ConfigSourceLocal:
		data, err := configsource.ReadLocal(m.homeDir, *src)
		if err != nil {
			m.setError(name, err.Error())
			return err
		}
		if isActive {
			if applier == nil {
				return errors.New("config applier is not configured")
			}
			if err := applier(data, svc); err != nil {
				m.setError(name, err.Error())
				return err
			}
			m.rememberResolved(data, svc)
		}
		_ = configsource.WriteSourceState(m.homeDir, name, data)
		m.clearError(name)
		if isActive {
			m.setCurrentSource(name)
		}
		return nil
	case config.ConfigSourceRemote:
		res, err := configsource.FetchRemote(ctx, m.homeDir, *src)
		if err != nil {
			m.setError(name, err.Error())
			return err
		}
		if isActive {
			if err := m.applyWithRemoteCache(src, svc, applier, res.Data, res.Meta, true); err != nil {
				m.setError(name, err.Error())
				return err
			}
			m.rememberResolved(res.Data, svc)
		} else {
			if err := configsource.WriteRemoteCache(m.homeDir, name, res.Data, res.Meta); err != nil {
				m.setError(name, err.Error())
				return err
			}
		}
		m.clearError(name)
		if isActive {
			m.setCurrentSource(name)
		}
		log.Infoln("[ConfigSource] refreshed %s (%s)", name, configsource.MaskURL(src.URL))
		return nil
	default:
		return fmt.Errorf("unsupported config source type %q", src.Type)
	}
}

// ActivateSource switches the active config source and applies it.
func (m *Manager) ActivateSource(ctx context.Context, name string) error {
	if m.explicit {
		return fmt.Errorf("%w: activate %q", ErrExplicitMode, name)
	}
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	if err := m.backupBeforeActivate(name); err != nil {
		return err
	}
	m.applyMu.Lock()
	err := m.activateSource(ctx, name)
	m.applyMu.Unlock()
	if err != nil {
		return err
	}
	m.RestartRefresh()
	return nil
}

func (m *Manager) activateSource(ctx context.Context, name string) error {
	m.mu.RLock()
	svc := m.service
	applier := m.applier
	m.mu.RUnlock()
	if svc == nil {
		return errors.New("service config is not initialized")
	}
	src, ok := svc.FindSource(name)
	if !ok {
		return fmt.Errorf("config source %q not found", name)
	}
	var data []byte
	var err error
	commitCache := false
	var meta configsource.RemoteMeta
	var fetchFallbackErr error
	switch src.Type {
	case config.ConfigSourceLocal:
		data, err = configsource.ReadLocal(m.homeDir, *src)
		if err != nil {
			m.setError(name, err.Error())
			return err
		}
	case config.ConfigSourceRemote:
		res, fetchErr := configsource.FetchRemote(ctx, m.homeDir, *src)
		if fetchErr != nil {
			cached, _, cacheErr := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL)
			if cacheErr != nil {
				m.setError(name, fetchErr.Error())
				m.setFromCache(name, false)
				return fetchErr
			}
			data = cached
			fetchFallbackErr = fetchErr
			m.setError(name, fetchErr.Error())
			m.setFromCache(name, true)
		} else {
			data = res.Data
			meta = res.Meta
			commitCache = true
		}
	default:
		return fmt.Errorf("unsupported config source type %q", src.Type)
	}
	if applier == nil {
		return errors.New("config applier is not configured")
	}

	clone, err := cloneServiceConfig(svc)
	if err != nil {
		return err
	}
	clone.ActiveConfigSource = name
	// Persist the new active source before touching runtime; if applying fails,
	// restore the previous service.yaml so disk and runtime stay consistent.
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		return err
	}
	if err := m.applyWithRemoteCache(src, clone, applier, data, meta, commitCache); err != nil {
		m.setError(name, err.Error())
		if saveErr := config.SaveServiceConfig(m.servicePath, svc); saveErr != nil {
			log.Warnln("[ConfigSource] restore service config after failed activation failed: %s", saveErr.Error())
		}
		return err
	}
	m.rememberResolved(data, clone)
	m.mu.Lock()
	m.service = clone
	m.serviceFromFile = true
	m.mu.Unlock()
	if src.Type == config.ConfigSourceLocal {
		_ = configsource.WriteSourceState(m.homeDir, name, data)
	}
	if fetchFallbackErr == nil {
		m.clearError(name)
	}
	m.setCurrentSource(name)
	return nil
}

// UpdateSource creates or replaces a config source definition.
func (m *Manager) UpdateSource(src config.ConfigSource) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.mu.Lock()
	if m.service == nil {
		m.mu.Unlock()
		return errors.New("service config is not initialized")
	}
	clone, err := cloneServiceConfig(m.service)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	replaced := false
	definitionChanged := false
	for i := range clone.ConfigSources {
		if clone.ConfigSources[i].Name == src.Name {
			previous := clone.ConfigSources[i]
			clone.ConfigSources[i] = src
			replaced = true
			definitionChanged = previous.Type != src.Type || previous.URL != src.URL || previous.Path != src.Path ||
				previous.Proxy != src.Proxy || !reflect.DeepEqual(previous.Header, src.Header)
			break
		}
	}
	if !replaced {
		clone.ConfigSources = append(clone.ConfigSources, src)
		definitionChanged = true
	}
	if err := clone.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		m.mu.Unlock()
		return err
	}
	if err := m.backupServiceFile("before-source-update", src.Name); err != nil {
		m.mu.Unlock()
		return err
	}
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		m.mu.Unlock()
		return err
	}
	m.service = clone
	m.serviceFromFile = true
	delete(m.lastErrors, src.Name)
	delete(m.errorHistory, src.Name)
	delete(m.lastSuccess, src.Name)
	if definitionChanged {
		delete(m.lastFromCache, src.Name)
	}
	m.mu.Unlock()
	if definitionChanged {
		if err := configsource.DeleteRemoteCache(m.homeDir, src.Name); err != nil {
			log.Warnln("[ConfigSource] clear cache for changed source %q failed: %s", src.Name, err.Error())
		}
	}
	m.RestartRefresh()
	return nil
}

// DeleteSource removes a non-active config source.
func (m *Manager) DeleteSource(name string) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.mu.Lock()
	if m.service == nil {
		m.mu.Unlock()
		return errors.New("service config is not initialized")
	}
	if m.service.ActiveConfigSource == name {
		m.mu.Unlock()
		return fmt.Errorf("config source %q is active; switch to another source first", name)
	}
	clone, err := cloneServiceConfig(m.service)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	idx := -1
	for i := range clone.ConfigSources {
		if clone.ConfigSources[i].Name == name {
			idx = i
			break
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return fmt.Errorf("config source %q not found", name)
	}
	clone.ConfigSources = append(clone.ConfigSources[:idx], clone.ConfigSources[idx+1:]...)
	if err := clone.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		m.mu.Unlock()
		return err
	}
	if err := m.backupServiceFile("before-source-delete", name); err != nil {
		m.mu.Unlock()
		return err
	}
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		m.mu.Unlock()
		return err
	}
	m.service = clone
	delete(m.lastErrors, name)
	delete(m.errorHistory, name)
	delete(m.lastSuccess, name)
	delete(m.lastFromCache, name)
	if m.currentSource == name {
		m.currentSource = clone.ActiveConfigSource
	}
	m.mu.Unlock()
	if err := configsource.DeleteRemoteCache(m.homeDir, name); err != nil {
		log.Warnln("[ConfigSource] delete cache for source %q failed: %s", name, err.Error())
	}
	m.RestartRefresh()
	return nil
}

// SourcesStatus returns all config sources with cache/runtime status.
func (m *Manager) SourcesStatus() []SourceStatus {
	m.mu.RLock()
	if m.service == nil {
		m.mu.RUnlock()
		return nil
	}
	clone, err := cloneServiceConfig(m.service)
	active := ""
	if err == nil && clone != nil {
		active = clone.ActiveConfigSource
	} else {
		active = m.service.ActiveConfigSource
	}
	lastErrors := make(map[string]string, len(m.lastErrors))
	for k, v := range m.lastErrors {
		lastErrors[k] = v
	}
	errorHistory := make(map[string][]SourceErrorEntry, len(m.errorHistory))
	for k, v := range m.errorHistory {
		errorHistory[k] = append([]SourceErrorEntry(nil), v...)
	}
	lastSuccess := make(map[string]time.Time, len(m.lastSuccess))
	for k, v := range m.lastSuccess {
		lastSuccess[k] = v
	}
	lastFromCache := make(map[string]bool, len(m.lastFromCache))
	for k, v := range m.lastFromCache {
		lastFromCache[k] = v
	}
	nextRefreshAt := m.nextRefreshAt
	explicit := m.explicit
	svc := m.service
	m.mu.RUnlock()
	if svc == nil {
		return nil
	}
	statuses := make([]SourceStatus, 0, len(svc.ConfigSources))
	for _, src := range svc.ConfigSources {
		status := SourceStatus{
			ConfigSource: src,
			Active:       src.Name == active,
			FromCache:    lastFromCache[src.Name],
			LastError:    lastErrors[src.Name],
		}
		if history := errorHistory[src.Name]; len(history) > 0 {
			status.ErrorHistory = history
			last := history[len(history)-1]
			lastTime := last.Time
			status.LastErrorAt = &lastTime
		}
		if successAt, ok := lastSuccess[src.Name]; ok {
			t := successAt
			status.LastSuccessAt = &t
		}
		if meta, ok := configsource.ReadRemoteMeta(m.homeDir, src.Name); ok &&
			(src.Type != config.ConfigSourceRemote || configsource.CacheMatchesURL(meta, src.URL)) &&
			(src.Type != config.ConfigSourceLocal || configsource.CacheMatchesLocal(meta)) {
			updated := meta.UpdatedAt
			checked := meta.CheckedAt
			status.UpdatedAt = &updated
			status.CheckedAt = &checked
			status.Size = meta.Size
			status.SHA256 = meta.SHA256
			status.SubscriptionUserInfo = meta.SubscriptionUserInfo
			if status.LastSuccessAt == nil && !checked.IsZero() {
				t := checked
				status.LastSuccessAt = &t
			}
		}
		if src.Type == config.ConfigSourceRemote && src.Name == active && !explicit &&
			src.SourceRefreshInterval() > 0 && !nextRefreshAt.IsZero() {
			t := nextRefreshAt
			status.NextRefreshAt = &t
		}
		statuses = append(statuses, status)
	}
	return statuses
}

// CurrentSource returns the currently resolved source name.
func (m *Manager) CurrentSource() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.currentSource
}

// StartAutoRefresh starts a refresh loop for the active remote source.
func (m *Manager) StartAutoRefresh() {
	m.RestartRefresh()
}

// RestartRefresh stops the current refresh loop and starts a new one if needed.
func (m *Manager) RestartRefresh() {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	m.stopRefreshLocked()
	if m.explicit {
		return
	}
	m.mu.RLock()
	svc := m.service
	applier := m.applier
	m.mu.RUnlock()
	if svc == nil || applier == nil {
		return
	}
	src, ok := svc.ActiveSource()
	if !ok || src.Type != config.ConfigSourceRemote || src.SourceRefreshInterval() <= 0 {
		return
	}
	interval := src.SourceRefreshInterval()
	name := src.Name
	ctx, cancel := context.WithCancel(context.Background())
	m.mu.Lock()
	m.refreshCancel = cancel
	m.nextRefreshAt = time.Now().Add(interval)
	m.mu.Unlock()
	m.refreshWG.Add(1)
	go func() {
		defer m.refreshWG.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				m.mu.Lock()
				if ctx.Err() == nil {
					m.nextRefreshAt = time.Now().Add(interval)
				}
				m.mu.Unlock()
				if err := m.RefreshSource(ctx, name); err != nil {
					log.Warnln("[ConfigSource] auto refresh %q failed: %s", name, err.Error())
				}
			}
		}
	}()
}

func (m *Manager) stopRefresh() {
	m.refreshMu.Lock()
	defer m.refreshMu.Unlock()
	m.stopRefreshLocked()
}

func (m *Manager) stopRefreshLocked() {
	m.mu.Lock()
	cancel := m.refreshCancel
	m.refreshCancel = nil
	m.nextRefreshAt = time.Time{}
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	m.refreshWG.Wait()
}

// Stop stops background refresh tasks.
func (m *Manager) Stop() {
	m.stopRefresh()
}

func (m *Manager) setCurrentSource(name string) {
	m.mu.Lock()
	m.currentSource = name
	m.mu.Unlock()
}

func (m *Manager) setError(name, err string) {
	m.mu.Lock()
	m.lastErrors[name] = err
	entry := SourceErrorEntry{Time: time.Now(), Error: err}
	history := append(m.errorHistory[name], entry)
	if len(history) > 10 {
		history = history[len(history)-10:]
	}
	m.errorHistory[name] = history
	m.mu.Unlock()
}

func (m *Manager) clearError(name string) {
	m.mu.Lock()
	delete(m.lastErrors, name)
	m.lastFromCache[name] = false
	m.lastSuccess[name] = time.Now()
	m.mu.Unlock()
}

func (m *Manager) setFromCache(name string, value bool) {
	m.mu.Lock()
	m.lastFromCache[name] = value
	m.mu.Unlock()
}
