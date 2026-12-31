package configmanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/yaml"
	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/component/geodata"
	"github.com/metacubex/mihomo/component/proxystate"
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
	Pending              bool               `json:"pending,omitempty"`
	Temporary            bool               `json:"temporary,omitempty"`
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
	previews         []*preview
	previewTimer     *time.Timer
	resolveOnResume  bool
	temporary        bool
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

// PatchGeneral serializes the live change, persistence and snapshot publication
// with full applies. The edit callback only sets fields in the incoming patch.
func (m *Manager) PatchGeneral(patch func(*config.General), edit func(*config.ServiceConfig)) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	before := executor.SnapshotGeneral()
	if err := executor.PatchGeneral(patch); err != nil {
		return err
	}
	delta := &config.ServiceConfig{}
	edit(delta)
	if err := m.updateServiceOverridesLocked(edit, delta); err != nil {
		if rollbackErr := executor.RestoreGeneral(before); rollbackErr != nil {
			return fmt.Errorf("%w (rollback runtime config failed: %v)", err, rollbackErr)
		}
		return err
	}
	return nil
}

// Called with m.mu held. Published snapshots are immutable, including those
// referenced by unconsumed previews.
func (m *Manager) applyRuntimeDeltaLocked(delta *config.ServiceConfig) {
	if m.lastRaw != nil && delta != nil {
		raw := *m.lastRaw
		delta.ApplyRuntimeOverrides(&raw)
		m.lastRaw = &raw
	}
}

func (m *Manager) rememberResolved(data []byte, svc *config.ServiceConfig) {
	m.rememberConfig(data, svc, false)
}

func (m *Manager) rememberConfig(data []byte, svc *config.ServiceConfig, temporary bool) {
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
	m.temporary = temporary
	if temporary {
		m.resolveOnResume = false
	}
	m.lastBytes = append([]byte(nil), data...)
	m.lastRaw = raw
	m.mu.Unlock()
}

// SetTemporaryConfig records a temporarily applied Clash YAML so effective
// previews, diffs and health diagnostics match the running configuration.
func (m *Manager) SetTemporaryConfig(data []byte) {
	m.rememberConfig(data, m.Service(), true)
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
	return m.updateServiceLocked(ctx, svc, apply)
}

// EditService holds serviceMu across the entire read/modify/write operation.
// A later patch supersedes only the fields it actually changes.
func (m *Manager) EditService(ctx context.Context, apply bool, edit func(*config.ServiceConfig) error) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	svc, err := m.CloneService()
	if err != nil {
		return err
	}
	if err := edit(svc); err != nil {
		return err
	}
	return m.updateServiceLocked(ctx, svc, apply)
}

func (m *Manager) updateServiceLocked(ctx context.Context, svc *config.ServiceConfig, apply bool) error {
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
		m.mu.Lock()
		m.resolveOnResume = true
		m.mu.Unlock()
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
		defer m.RestartRefresh()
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

func restoreRemoteCache(homeDir, name string, snapshot remoteCacheSnapshot) error {
	if snapshot.existed {
		return configsource.WriteRemoteCache(homeDir, name, snapshot.data, snapshot.meta)
	}
	return configsource.DeleteRemoteCache(homeDir, name)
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
			return errors.Join(err, restoreRemoteCache(m.homeDir, src.Name, snapshot))
		}
	}
	if err := applier(data, svc); err != nil {
		if commitCache {
			return errors.Join(err, restoreRemoteCache(m.homeDir, src.Name, snapshot))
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
	return m.resolveActive(m.Service(), false, nil)
}

// ResolveStartup avoids polling a remote subscription while the proxy is off.
// Prefer its last valid snapshot. The first resume resolves the live source.
func (m *Manager) ResolveStartup() ([]byte, error) {
	svc := m.Service()
	src, ok := svc.ActiveSource()
	pausedRemote := !m.explicit && ok && src.Type == config.ConfigSourceRemote && !svc.ProxyEnabled
	if svc == nil || svc.ProxyEnabled {
		return m.ResolveActive()
	}
	finish := geodata.DeferStartupDownloads()
	data, err := m.resolveActive(svc, pausedRemote, nil)
	deferred := finish()
	if err != nil && deferred {
		// Keep the manager reachable. Never persist the placeholder or
		// open listeners with it. Enabling requires a successful live load.
		log.Infoln("[ConfigSource] waiting for proxy startup to initialize geodata")
		data = []byte("rules: ['MATCH,REJECT']\n")
		m.rememberResolved(data, svc)
		m.setCurrentSource("")
		err = nil
	}
	if (pausedRemote || deferred) && err == nil {
		m.mu.Lock()
		m.resolveOnResume = true
		m.mu.Unlock()
	}
	return data, err
}

func (m *Manager) resolveActive(svc *config.ServiceConfig, offline bool, apply Applier) ([]byte, error) {
	// Applying a valid candidate can still fail (for example on bind). Never
	// fall back to a different source or publish its cache on an apply error.
	accept := func(data []byte) error {
		if apply != nil {
			return apply(data, svc)
		}
		return nil
	}
	if m.explicit {
		if len(m.explicitBytes) > 0 {
			if err := validateResolvedConfig(m.explicitBytes, svc); err != nil {
				return nil, err
			}
			if applyErr := accept(m.explicitBytes); applyErr != nil {
				return nil, applyErr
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
			if applyErr := accept(data); applyErr != nil {
				return nil, applyErr
			}
			m.setCurrentSource("local")
			m.rememberResolved(data, svc)
			return data, nil
		}
	}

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
		if applyErr := accept(data); applyErr != nil {
			return nil, applyErr
		}
		_ = configsource.WriteSourceState(m.homeDir, src.Name, data)
		m.clearError(src.Name)
		m.setCurrentSource(src.Name)
		m.rememberResolved(data, svc)
		return data, nil

	case config.ConfigSourceRemote:
		var res *configsource.FetchResult
		var err error
		if offline {
			err = errors.New("remote fetch deferred until proxy resumes")
		} else {
			res, err = configsource.FetchRemote(context.Background(), m.homeDir, *src)
		}
		if err == nil {
			if valErr := validateResolvedConfig(res.Data, svc); valErr != nil {
				err = valErr
				m.setError(src.Name, err.Error())
			} else {
				if applyErr := accept(res.Data); applyErr != nil {
					return nil, applyErr
				}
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
				if applyErr := accept(data); applyErr != nil {
					return nil, applyErr
				}
				if !offline {
					log.Warnln("[ConfigSource] fetch %s failed (%s), using cached snapshot", configsource.MaskURL(src.URL), err.Error())
					m.setError(src.Name, err.Error())
				}
				m.setFromCache(src.Name, true)
				m.setCurrentSource(src.Name)
				m.rememberResolved(data, svc)
				return data, nil
			}
		}
		// no cache: fall back to local source/default local config
		if !offline {
			log.Warnln("[ConfigSource] fetch %s failed (%s) and no cached snapshot, falling back to local config", configsource.MaskURL(src.URL), err.Error())
			m.setError(src.Name, err.Error())
		}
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
		if applyErr := accept(data); applyErr != nil {
			return nil, applyErr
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
	return m.ReloadAndApply(nil)
}

// ReloadAndApply serializes a full SIGHUP reload with API changes and refresh
// jobs. Keep the running service and resolved source on an application error.
func (m *Manager) ReloadAndApply(apply Applier) (*config.ServiceConfig, []byte, error) {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()

	svc := m.Service()
	fromDisk := false
	if data, err := os.ReadFile(m.servicePath); err == nil {
		if err := config.ValidateServiceConfigYAML(data); err != nil {
			return nil, nil, fmt.Errorf("decode service config: %w", err)
		}
		svc = config.DefaultServiceConfig()
		if err := yaml.Unmarshal(data, svc); err != nil {
			return nil, nil, fmt.Errorf("decode service config: %w", err)
		}
		if err := svc.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
			return nil, nil, err
		}
		fromDisk = true
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, err
	}

	m.applyMu.Lock()
	data, err := m.resolveActive(svc, false, apply)
	if err == nil && fromDisk {
		m.mu.Lock()
		m.service = svc
		m.serviceFromFile = true
		m.mu.Unlock()
	}
	m.applyMu.Unlock()
	if err != nil {
		return nil, nil, err
	}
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
	return m.updateServiceOverridesLocked(update, nil)
}

func (m *Manager) updateServiceOverridesLocked(update func(*config.ServiceConfig), delta *config.ServiceConfig) error {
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
	m.applyRuntimeDeltaLocked(delta)
	return nil
}

// EditDisabledRules serializes reading rule indices, persisting stable keys
// and updating their live wrappers with the publication of new rule sets.
func (m *Manager) EditDisabledRules(prepare func() ([]string, error), publish func()) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	keys, err := prepare()
	if err != nil {
		return err
	}
	if err := m.updateServiceOverridesLocked(func(svc *config.ServiceConfig) {
		svc.DisabledRules = keys
	}, nil); err != nil {
		return err
	}
	publish()
	return nil
}

// SetProxyEnabled toggles the runtime proxy state and persists the preference
// to service.yaml so restarts keep the same state.
func (m *Manager) SetProxyEnabled(enabled bool) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	wasPaused := executor.ProxyPaused()
	willPause := !enabled
	if wasPaused != willPause {
		defer m.RestartRefresh()
		if !enabled {
			m.stopRefresh()
		} else {
			m.mu.RLock()
			pending := m.resolveOnResume
			m.mu.RUnlock()
			if pending {
				if err := m.ApplyActive(context.Background()); err != nil {
					return err
				}
			}
		}
	}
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
	return m.applyActive(ctx, "")
}

func (m *Manager) ReloadPreview(ctx context.Context, id string) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	return m.applyActive(ctx, id)
}

func (m *Manager) applyActive(ctx context.Context, id string) error {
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
		if id != "" {
			return ErrPreviewExpired
		}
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
	_, err := m.loadSource(ctx, svc, src, applier, id, forceReload)
	return err
}

type loadMode int

const (
	autoRefresh loadMode = iota
	manualRefresh
	forceReload
)

// RefreshSource fetches/reads the named source and applies it if needed.
func (m *Manager) RefreshSource(ctx context.Context, name string) error {
	if m.explicit {
		return fmt.Errorf("%w: refresh %q", ErrExplicitMode, name)
	}
	m.mu.RLock()
	before, base := m.service, m.lastRaw
	m.mu.RUnlock()
	src, ok := before.FindSource(name)
	if !ok || src.Type != config.ConfigSourceRemote {
		_, err := m.refreshSource(ctx, name, "", autoRefresh)
		return err
	}
	// Do not block a rule edit on a subscription download. Recheck the
	// identity and revision at publication, using the latest disabled keys.
	p, fetchErr := m.readSource(ctx, src, "", false, false)
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	m.mu.RLock()
	svc, applier, current := m.service, m.applier, m.lastRaw
	m.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	latest, ok := svc.FindSource(name)
	if !ok || !reflect.DeepEqual(src, latest) || before.ActiveConfigSource != svc.ActiveConfigSource || base != current {
		return ErrPreviewExpired
	}
	_, err := m.publishSource(ctx, svc, latest, applier, p, fetchErr, autoRefresh)
	return err
}

func (m *Manager) RefreshPreview(ctx context.Context, name, id string) error {
	_, err := m.RefreshPreviewWithResult(ctx, name, id)
	return err
}

// RefreshPreviewWithResult reports whether this request actually replaced the
// running configuration. Only a replacement requires closing connections.
func (m *Manager) RefreshPreviewWithResult(ctx context.Context, name, id string) (bool, error) {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	return m.refreshSource(ctx, name, id, manualRefresh)
}

func (m *Manager) refreshSource(ctx context.Context, name, id string, mode loadMode) (bool, error) {
	if m.explicit {
		return false, fmt.Errorf("%w: refresh %q", ErrExplicitMode, name)
	}
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	m.mu.RLock()
	svc, applier := m.service, m.applier
	m.mu.RUnlock()
	src, ok := svc.FindSource(name)
	if !ok {
		return false, fmt.Errorf("config source %q not found", name)
	}
	return m.loadSource(ctx, svc, src, applier, id, mode)
}

// An HTTP 304 only compares against disk. Temporary YAML, local fallback and
// saved overrides can all differ from what is currently running.
func (m *Manager) matchesRunningSource(name string, data []byte, svc *config.ServiceConfig) bool {
	m.mu.RLock()
	current := m.lastRaw
	same := m.currentSource == name && !m.temporary && !m.resolveOnResume && bytes.Equal(data, m.lastBytes)
	m.mu.RUnlock()
	if !same || current == nil {
		return false
	}
	raw, err := config.UnmarshalRawConfig(data)
	if err != nil {
		return false
	}
	svc.ApplyToRaw(raw)
	return reflect.DeepEqual(raw, current)
}

func (m *Manager) loadSource(ctx context.Context, svc *config.ServiceConfig, src *config.ConfigSource, applier Applier, id string, mode loadMode) (bool, error) {
	p, err := m.readSource(ctx, src, id, mode == forceReload, false)
	return m.publishSource(ctx, svc, src, applier, p, err, mode)
}

// publishSource runs with applyMu held.
func (m *Manager) publishSource(ctx context.Context, svc *config.ServiceConfig, src *config.ConfigSource, applier Applier, p *preview, err error, mode loadMode) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	applied := false
	if err == nil {
		remote := src.Type == config.ConfigSourceRemote
		switch {
		case svc.ActiveConfigSource != src.Name:
			if remote {
				if err = validateResolvedConfig(p.data, svc); err == nil {
					err = configsource.WriteRemoteCache(m.homeDir, src.Name, p.data, p.meta)
				}
			}
		case mode != forceReload && remote && m.matchesRunningSource(src.Name, p.data, svc):
			err = configsource.UpdateRemoteCheck(m.homeDir, src.Name, p.data, p.meta)
		default:
			if mode == manualRefresh {
				if err := m.BackupBeforeReload(); err != nil {
					return false, fmt.Errorf("backup before refresh: %w", err)
				}
			}
			err = m.applyWithRemoteCache(src, svc, applier, p.data, p.meta, remote && p.fallback == nil)
			applied = err == nil
		}
	}
	if err != nil {
		if !errors.Is(err, ErrPreviewExpired) {
			m.setError(src.Name, err.Error())
		}
		return false, err
	}
	if applied {
		m.rememberResolved(p.data, svc)
		m.setCurrentSource(src.Name)
	}
	m.recordSourceLoad(src, p)
	return applied, nil
}

func (m *Manager) recordSourceLoad(src *config.ConfigSource, p *preview) {
	if src.Type == config.ConfigSourceLocal {
		_ = configsource.WriteSourceState(m.homeDir, src.Name, p.data)
	}
	if p.fallback != nil {
		m.setError(src.Name, p.fallback.Error())
		m.setFromCache(src.Name, true)
	} else {
		m.clearError(src.Name)
	}
}

// ActivateSource switches the active config source and applies it.
func (m *Manager) ActivateSource(ctx context.Context, name string) error {
	return m.ActivatePreview(ctx, name, "")
}

func (m *Manager) ActivatePreview(ctx context.Context, name, id string) error {
	return m.activate(ctx, name, id, nil, "")
}

var ErrInvalidSource = errors.New("invalid source definition")
var ErrSourceExists = errors.New("配置源名称已存在，请选择其他名称")

// CreateSource checks uniqueness under the same lock as publication, including
// combined create-and-activate requests from concurrently opened forms.
func (m *Manager) CreateSource(ctx context.Context, src config.ConfigSource, activate bool) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	if activate && m.explicit {
		return ErrExplicitMode
	}
	src.Name = strings.TrimSpace(src.Name)
	if _, ok := m.Service().FindSource(src.Name); ok {
		return ErrSourceExists
	}
	if activate {
		return m.activateServiceLocked(ctx, src.Name, "", &src, "")
	}
	return m.updateSourceLocked(src)
}

// SaveAndActivateSource stages the edit (including an optional rename) without
// publishing it to other readers or invalidating the previous working cache.
func (m *Manager) SaveAndActivateSource(ctx context.Context, src config.ConfigSource, previous string) error {
	return m.activate(ctx, src.Name, "", &src, previous)
}

func (m *Manager) activate(ctx context.Context, name, id string, edit *config.ConfigSource, previous string) error {
	if m.explicit {
		return fmt.Errorf("%w: activate %q", ErrExplicitMode, name)
	}
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	return m.activateServiceLocked(ctx, name, id, edit, previous)
}

func (m *Manager) activateServiceLocked(ctx context.Context, name, id string, edit *config.ConfigSource, previous string) error {
	m.applyMu.Lock()
	err := m.activateLocked(ctx, name, id, edit, previous)
	m.applyMu.Unlock()
	if err == nil {
		m.RestartRefresh()
	}
	return err
}

func (m *Manager) activateLocked(ctx context.Context, name, id string, edit *config.ConfigSource, previous string) error {
	m.mu.RLock()
	before, applier := m.service, m.applier
	m.mu.RUnlock()
	if before == nil {
		return errors.New("service config is not initialized")
	}
	next, err := cloneServiceConfig(before)
	if err != nil {
		return err
	}
	rename := previous != "" && previous != name
	if edit != nil {
		existing, found := next.FindSource(name)
		if rename {
			if found {
				return fmt.Errorf("%w: config source %q already exists", ErrInvalidSource, name)
			}
			existing, found = next.FindSource(previous)
			if !found {
				return fmt.Errorf("%w: config source %q not found", ErrInvalidSource, previous)
			}
		}
		if found {
			*existing = *edit
		} else {
			next.ConfigSources = append(next.ConfigSources, *edit)
		}
	}
	next.ActiveConfigSource = name
	if err := next.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidSource, err)
	}
	src, ok := next.FindSource(name)
	if !ok {
		return fmt.Errorf("%w: config source %q not found", ErrInvalidSource, name)
	}
	if edit != nil {
		if err := m.checkLocalPath(next, src); err != nil {
			return err
		}
	}
	// A combined save must validate the new definition, never fall back to
	// bytes downloaded using the previous URL, proxy or credentials.
	candidate, err := m.readSource(ctx, src, id, edit == nil, edit != nil)
	if err != nil {
		if edit == nil && !errors.Is(err, ErrPreviewExpired) {
			m.setError(name, err.Error())
			m.setFromCache(name, false)
		}
		return err
	}
	if applier == nil {
		return errors.New("config applier is not configured")
	}
	if err := validateResolvedConfig(candidate.data, next); err != nil {
		if edit == nil {
			m.setError(name, err.Error())
		}
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := m.backupBeforeActivate(name); err != nil {
		return err
	}
	// Retain the actual file bytes, including comments and omitted fields.
	previousFile, readErr := os.ReadFile(m.servicePath)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	if err := config.SaveServiceConfig(m.servicePath, next); err != nil {
		return err
	}
	commitCache := src.Type == config.ConfigSourceRemote && candidate.fallback == nil
	if err := m.applyWithRemoteCache(src, next, applier, candidate.data, candidate.meta, commitCache); err != nil {
		if edit == nil {
			m.setError(name, err.Error())
		}
		var restoreErr error
		if readErr == nil {
			restoreErr = writeBackupFile(m.servicePath, previousFile)
		} else {
			restoreErr = os.Remove(m.servicePath)
		}
		if restoreErr != nil {
			return fmt.Errorf("%w (restore service.yaml: %v)", err, restoreErr)
		}
		return err
	}
	m.rememberResolved(candidate.data, next)
	m.mu.Lock()
	if rename {
		m.moveSourceRuntimeStateLocked(previous, name)
	}
	if edit != nil {
		delete(m.errorHistory, name)
	}
	m.service = next
	m.serviceFromFile = true
	m.currentSource = name
	m.resolveOnResume = false
	m.mu.Unlock()
	m.recordSourceLoad(src, candidate)
	if rename {
		if err := configsource.DeleteRemoteCache(m.homeDir, previous); err != nil {
			log.Warnln("[ConfigSource] clean old cache %q: %s", previous, err)
		}
	}
	return nil
}

// UpdateSource creates or replaces a config source definition.
func (m *Manager) UpdateSource(src config.ConfigSource) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	return m.updateSourceLocked(src)
}

func (m *Manager) updateSourceLocked(src config.ConfigSource) error {
	// Do not replace a source while a completed refresh is publishing.
	// Release applyMu before waiting for the old refresh loop to stop.
	m.applyMu.Lock()
	err := m.saveSourceLocked(src)
	m.applyMu.Unlock()
	if err == nil {
		m.RestartRefresh()
	}
	return err
}

func (m *Manager) saveSourceLocked(src config.ConfigSource) error {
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
	if err := m.checkLocalPath(clone, &src); err != nil {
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
		if src.Name == clone.ActiveConfigSource {
			m.resolveOnResume = true
		}
		delete(m.lastFromCache, src.Name)
	}
	m.mu.Unlock()
	if definitionChanged {
		if err := configsource.DeleteRemoteCache(m.homeDir, src.Name); err != nil {
			log.Warnln("[ConfigSource] clear cache for changed source %q failed: %s", src.Name, err.Error())
		}
	}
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
	active := m.service.ActiveConfigSource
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
	pending, temporary := m.resolveOnResume, m.temporary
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
			Pending:      src.Name == active && pending,
			Temporary:    src.Name == active && temporary,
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
	session := proxystate.Session()
	if m.explicit || session.Err() != nil {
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
	ctx, cancel := context.WithCancel(session)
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
				if err := m.RefreshSource(ctx, name); err != nil && ctx.Err() == nil {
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
	m.mu.Lock()
	if m.previewTimer != nil {
		m.previewTimer.Stop()
		m.previewTimer = nil
	}
	m.previews = nil
	m.mu.Unlock()
}

func (m *Manager) setCurrentSource(name string) {
	m.mu.Lock()
	m.currentSource = name
	m.resolveOnResume = false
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
