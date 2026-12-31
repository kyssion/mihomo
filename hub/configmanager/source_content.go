package configmanager

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"
)

// SourceContent is the editable content or cached snapshot of a config source.
type SourceContent struct {
	Name                 string     `json:"name"`
	Type                 string     `json:"type"`
	ReadOnly             bool       `json:"readonly"`
	Snapshot             bool       `json:"snapshot,omitempty"`
	Path                 string     `json:"path,omitempty"`
	Content              string     `json:"content"`
	Size                 int        `json:"size"`
	SHA256               string     `json:"sha256"`
	UpdatedAt            *time.Time `json:"updatedAt,omitempty"`
	CheckedAt            *time.Time `json:"checkedAt,omitempty"`
	SubscriptionUserInfo string     `json:"subscription-user-info,omitempty"`
}

// SourceTestResult is the result of testing a config source connection and
// validating its YAML without persisting it.
type SourceTestResult struct {
	Status               string     `json:"status"`
	Type                 string     `json:"type"`
	Size                 int        `json:"size"`
	SHA256               string     `json:"sha256"`
	UpdatedAt            *time.Time `json:"updatedAt,omitempty"`
	SubscriptionUserInfo string     `json:"subscription-user-info,omitempty"`
}

func (m *Manager) sourceConfig(name string) (*config.ConfigSource, error) {
	m.mu.RLock()
	svc := m.service
	m.mu.RUnlock()
	if svc == nil {
		return nil, errors.New("service config is not initialized")
	}
	src, ok := svc.FindSource(name)
	if !ok {
		return nil, fmt.Errorf("config source %q not found", name)
	}
	copy := *src
	return &copy, nil
}

// ReadSourceContent returns the local source file content or the cached remote
// snapshot content.
func (m *Manager) ReadSourceContent(name string) (*SourceContent, error) {
	src, err := m.sourceConfig(name)
	if err != nil {
		return nil, err
	}
	switch src.Type {
	case config.ConfigSourceLocal:
		resolved := config.ResolveSourcePath(m.homeDir, src.Path)
		if !C.Path.IsSafePath(resolved) {
			return nil, fmt.Errorf("config source %q: %w", src.Name, C.Path.ErrNotSafePath(resolved))
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			return nil, err
		}
		info := &SourceContent{
			Name:     src.Name,
			Type:     src.Type,
			ReadOnly: false,
			Path:     resolved,
			Content:  string(data),
			Size:     len(data),
			SHA256:   configsource.ContentSHA256(data),
		}
		if stat, statErr := os.Stat(resolved); statErr == nil {
			updated := stat.ModTime()
			info.UpdatedAt = &updated
		}
		return info, nil
	case config.ConfigSourceRemote:
		data, meta, err := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL)
		if err != nil {
			return nil, err
		}
		sha := meta.SHA256
		if sha == "" {
			sha = configsource.ContentSHA256(data)
		}
		info := &SourceContent{
			Name:                 src.Name,
			Type:                 src.Type,
			ReadOnly:             true,
			Snapshot:             true,
			Content:              string(data),
			Size:                 len(data),
			SHA256:               sha,
			SubscriptionUserInfo: meta.SubscriptionUserInfo,
		}
		if !meta.UpdatedAt.IsZero() {
			updated := meta.UpdatedAt
			info.UpdatedAt = &updated
		}
		if !meta.CheckedAt.IsZero() {
			checked := meta.CheckedAt
			info.CheckedAt = &checked
		}
		return info, nil
	default:
		return nil, fmt.Errorf("unsupported config source type %q", src.Type)
	}
}

// Prevent newly edited definitions from silently sharing a writable file.
// Existing service files remain readable even if they contain old aliases.
func (m *Manager) checkLocalPath(svc *config.ServiceConfig, src *config.ConfigSource) error {
	if !strings.EqualFold(strings.TrimSpace(src.Type), config.ConfigSourceLocal) {
		return nil
	}
	path := filepath.Clean(config.ResolveSourcePath(m.homeDir, strings.TrimSpace(src.Path)))
	info, _ := os.Stat(path)
	for _, other := range svc.ConfigSources {
		if other.Name == strings.TrimSpace(src.Name) || other.Type != config.ConfigSourceLocal {
			continue
		}
		target := filepath.Clean(config.ResolveSourcePath(m.homeDir, other.Path))
		otherInfo, _ := os.Stat(target)
		if path == target || (info != nil && otherInfo != nil && os.SameFile(info, otherInfo)) {
			return fmt.Errorf("%w: 本地文件已由配置源 %q 使用，请选择独立文件", ErrInvalidSource, other.Name)
		}
	}
	return nil
}

// CopyLocalSource reserves a new file before publishing the source. The same
// service lock protects both the original and the optional activation.
func (m *Manager) CopyLocalSource(ctx context.Context, from string, dst config.ConfigSource, activate bool) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	if activate && m.explicit {
		return ErrExplicitMode
	}
	src, err := m.sourceConfig(from)
	if err != nil || src.Type != config.ConfigSourceLocal || dst.Type != config.ConfigSourceLocal {
		return fmt.Errorf("%w: 只能复制本地配置源", ErrInvalidSource)
	}
	dst.Name = strings.TrimSpace(dst.Name)
	dst.Path = strings.TrimSpace(dst.Path)
	svc := m.Service()
	if _, exists := svc.FindSource(dst.Name); exists {
		return ErrSourceExists
	}
	if dst.Name == "" || dst.Path == "" {
		return fmt.Errorf("%w: 请填写新名称和文件路径", ErrInvalidSource)
	}
	path := config.ResolveSourcePath(m.homeDir, dst.Path)
	if !C.Path.IsSafePath(path) || !C.Path.IsSafePath(config.ResolveSourcePath(m.homeDir, src.Path)) {
		return fmt.Errorf("%w: 复制路径超出允许范围", ErrInvalidSource)
	}
	if err := m.checkLocalPath(svc, &dst); err != nil {
		return err
	}
	data, err := configsource.ReadLocal(m.homeDir, *src)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: 目标文件已存在，请选择新路径", ErrInvalidSource)
	}
	if err != nil {
		return err
	}
	original, statErr := f.Stat()
	_, writeErr := f.Write(data)
	err = errors.Join(statErr, writeErr, f.Close(), ctx.Err())
	if err == nil {
		if activate {
			err = m.activateServiceLocked(ctx, dst.Name, "", &dst, "")
		} else {
			err = m.updateSourceLocked(dst)
		}
	}
	if err != nil {
		if current, statErr := os.Lstat(path); statErr == nil && original != nil && os.SameFile(original, current) {
			err = errors.Join(err, os.Remove(path))
		}
	}
	return err
}

// WriteSourceContent validates and atomically saves a local config source file.
// When apply is true and the source is active, the active config is reapplied.
func (m *Manager) WriteSourceContent(ctx context.Context, name, content string, apply bool) (*SourceContent, bool, error) {
	return m.WriteSourcePreview(ctx, name, content, apply, "")
}

func (m *Manager) WriteSourcePreview(ctx context.Context, name, content string, apply bool, id string) (*SourceContent, bool, error) {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	return m.writeSourceLocked(ctx, name, content, apply, id)
}

// The caller holds serviceMu and applyMu across the whole read-modify-write.
func (m *Manager) writeSourceLocked(ctx context.Context, name, content string, apply bool, id string) (*SourceContent, bool, error) {
	if id != "" {
		p, err := m.takePreview(id, "payload", "")
		if err != nil {
			return nil, false, err
		}
		if string(p.data) != content {
			return nil, false, ErrPreviewExpired
		}
	}
	src, err := m.sourceConfig(name)
	if err != nil {
		return nil, false, err
	}
	if src.Type != config.ConfigSourceLocal {
		return nil, false, fmt.Errorf("config source %q is remote and read-only; refresh it to update its cached snapshot", name)
	}
	// Old service files may still contain aliases created by earlier Web
	// versions. Require a separate path before editing either through the API.
	if err := m.checkLocalPath(m.Service(), src); err != nil {
		return nil, false, err
	}
	data := []byte(content)
	if len(data) == 0 {
		return nil, false, fmt.Errorf("local config source %q is empty", name)
	}
	if err := m.validateClashYAML(data); err != nil {
		return nil, false, err
	}
	resolved := config.ResolveSourcePath(m.homeDir, src.Path)
	if !C.Path.IsSafePath(resolved) {
		return nil, false, fmt.Errorf("config source %q: %w", name, C.Path.ErrNotSafePath(resolved))
	}
	oldData, readErr := os.ReadFile(resolved)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return nil, false, fmt.Errorf("read local config source %q: %w", name, readErr)
	}
	if readErr == nil && len(oldData) > 0 {
		if _, err := m.addBackup(BackupKindConfigSource, filepath.Base(resolved), name, "before-edit", oldData); err != nil {
			return nil, false, fmt.Errorf("snapshot config source %q before edit: %w", name, err)
		}
	}
	if err := configsource.WriteLocal(m.homeDir, *src, data); err != nil {
		return nil, false, err
	}
	applied := false
	svc := m.Service()
	isActive := svc != nil && svc.ActiveConfigSource == name
	if apply && isActive && !m.explicit {
		m.mu.RLock()
		applier := m.applier
		m.mu.RUnlock()
		if err := m.applyWithRemoteCache(src, svc, applier, data, configsource.RemoteMeta{}, false); err != nil {
			var rollbackErr error
			if readErr == nil {
				if len(oldData) > 0 {
					rollbackErr = configsource.WriteLocal(m.homeDir, *src, oldData)
				} else {
					rollbackErr = os.WriteFile(resolved, oldData, 0o600)
				}
			} else {
				rollbackErr = os.Remove(resolved)
				if errors.Is(rollbackErr, os.ErrNotExist) {
					rollbackErr = nil
				}
			}
			if rollbackErr != nil {
				return nil, false, fmt.Errorf("%w (rollback failed: %v)", err, rollbackErr)
			}
			return nil, false, err
		}
		m.rememberResolved(data, svc)
		m.setCurrentSource(name)
		applied = true
	} else if isActive && !m.explicit {
		m.mu.Lock()
		m.resolveOnResume = true
		m.mu.Unlock()
	}
	if err := configsource.WriteSourceState(m.homeDir, name, data); err != nil {
		log.Warnln("[ConfigSource] write source state %q failed: %s", name, err.Error())
	}
	m.clearError(name)
	info, err := m.ReadSourceContent(name)
	if err != nil {
		return nil, applied, err
	}
	return info, applied, nil
}

func (m *Manager) validateClashYAML(data []byte) error {
	if len(data) == 0 {
		return errors.New("configuration is empty")
	}
	svc := m.Service()
	if _, err := config.ParseWithService(data, svc); err != nil {
		return err
	}
	return nil
}

// TestSource tests a source definition (fetching remote URLs without saving a
// cache snapshot) and validates the resulting Clash YAML.
func (m *Manager) TestSource(ctx context.Context, src config.ConfigSource) (*SourceTestResult, error) {
	src.Type = strings.ToLower(strings.TrimSpace(src.Type))
	switch src.Type {
	case config.ConfigSourceLocal:
		if strings.TrimSpace(src.Path) == "" {
			return nil, errors.New("local path is required")
		}
		resolved := config.ResolveSourcePath(m.homeDir, src.Path)
		if !C.Path.IsSafePath(resolved) {
			return nil, C.Path.ErrNotSafePath(resolved)
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			return nil, err
		}
		if err := m.validateClashYAML(data); err != nil {
			return nil, err
		}
		result := &SourceTestResult{
			Status: "ok",
			Type:   config.ConfigSourceLocal,
			Size:   len(data),
			SHA256: configsource.ContentSHA256(data),
		}
		if stat, statErr := os.Stat(resolved); statErr == nil {
			updated := stat.ModTime()
			result.UpdatedAt = &updated
		}
		return result, nil
	case config.ConfigSourceRemote:
		if strings.TrimSpace(src.URL) == "" {
			return nil, errors.New("remote url is required")
		}
		u, err := url.Parse(strings.TrimSpace(src.URL))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return nil, errors.New("invalid remote url")
		}
		// Use a synthetic name so testing never reads or writes the cache of
		// the real source being edited.
		testSrc := src
		testSrc.Name = fmt.Sprintf("__connection_test_%d__", time.Now().UnixNano())
		res, err := configsource.FetchRemote(ctx, m.homeDir, testSrc)
		if err != nil {
			return nil, err
		}
		if err := m.validateClashYAML(res.Data); err != nil {
			return nil, fmt.Errorf("YAML validation failed: %w", err)
		}
		result := &SourceTestResult{
			Status:               "ok",
			Type:                 config.ConfigSourceRemote,
			Size:                 len(res.Data),
			SHA256:               configsource.ContentSHA256(res.Data),
			SubscriptionUserInfo: res.Meta.SubscriptionUserInfo,
		}
		if !res.Meta.UpdatedAt.IsZero() {
			updated := res.Meta.UpdatedAt
			result.UpdatedAt = &updated
		}
		return result, nil
	default:
		return nil, fmt.Errorf("unsupported config source type %q (use local or remote)", src.Type)
	}
}

// RenameSource renames a config source, preserving its cache snapshot and
// active state.
func (m *Manager) RenameSource(oldName, newName string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" {
		return errors.New("config source name is required")
	}
	if newName == "" {
		return errors.New("new config source name is required")
	}
	if strings.ContainsAny(newName, "/\\") || newName == "." || newName == ".." {
		return errors.New("config source name must not contain path separators")
	}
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
	idx := -1
	for i := range clone.ConfigSources {
		if clone.ConfigSources[i].Name == newName && oldName != newName {
			m.mu.Unlock()
			return fmt.Errorf("config source %q already exists", newName)
		}
		if clone.ConfigSources[i].Name == oldName {
			idx = i
		}
	}
	if idx < 0 {
		m.mu.Unlock()
		return fmt.Errorf("config source %q not found", oldName)
	}
	if oldName == newName {
		m.mu.Unlock()
		return nil
	}
	clone.ConfigSources[idx].Name = newName
	if clone.ActiveConfigSource == oldName {
		clone.ActiveConfigSource = newName
	}
	if err := clone.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
		m.mu.Unlock()
		return err
	}
	if err := m.backupServiceFile("before-source-rename", oldName); err != nil {
		m.mu.Unlock()
		return err
	}
	if err := configsource.RenameCache(m.homeDir, oldName, newName); err != nil {
		m.mu.Unlock()
		return fmt.Errorf("migrate config source cache: %w", err)
	}
	if err := config.SaveServiceConfig(m.servicePath, clone); err != nil {
		if rollbackErr := configsource.RenameCache(m.homeDir, newName, oldName); rollbackErr != nil {
			log.Warnln("[ConfigSource] rollback cache rename %q -> %q failed: %s", newName, oldName, rollbackErr.Error())
		}
		m.mu.Unlock()
		return err
	}
	wasActive := m.service.ActiveConfigSource == oldName
	m.service = clone
	m.serviceFromFile = true
	if m.currentSource == oldName {
		m.currentSource = newName
	}
	m.moveSourceRuntimeStateLocked(oldName, newName)
	m.mu.Unlock()
	if wasActive {
		m.RestartRefresh()
	}
	return nil
}

func (m *Manager) moveSourceRuntimeStateLocked(oldName, newName string) {
	if err, ok := m.lastErrors[oldName]; ok {
		m.lastErrors[newName] = err
		delete(m.lastErrors, oldName)
	}
	if history, ok := m.errorHistory[oldName]; ok {
		m.errorHistory[newName] = history
		delete(m.errorHistory, oldName)
	}
	if successAt, ok := m.lastSuccess[oldName]; ok {
		m.lastSuccess[newName] = successAt
		delete(m.lastSuccess, oldName)
	}
	if fromCache, ok := m.lastFromCache[oldName]; ok {
		m.lastFromCache[newName] = fromCache
		delete(m.lastFromCache, oldName)
	}
}
