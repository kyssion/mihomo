package configmanager

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/metacubex/mihomo/common/yaml"
	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/log"
)

const (
	backupDirName  = "backups"
	maxBackupFiles = 50

	BackupKindClashConfig   = "clash-config"
	BackupKindServiceConfig = "service-config"
	BackupKindConfigSource  = "config-source"
)

// BackupMeta describes a stored local configuration backup.
type BackupMeta struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Filename  string    `json:"filename"`
	Source    string    `json:"source,omitempty"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	Size      int       `json:"size"`
	SHA256    string    `json:"sha256"`
}

// BackupRecord is the downloadable JSON wrapper containing backup content.
type BackupRecord struct {
	BackupMeta
	Content string `json:"content"`
}

// BackupImport is the import payload for a backup JSON wrapper.
type BackupImport struct {
	Kind     string `json:"kind,omitempty"`
	Filename string `json:"filename,omitempty"`
	Source   string `json:"source,omitempty"`
	Content  string `json:"content"`
}

func (m *Manager) backupDir() string {
	return filepath.Join(m.homeDir, backupDirName)
}

func newBackupID() string {
	suffix := make([]byte, 3)
	if _, err := rand.Read(suffix); err != nil {
		return time.Now().UTC().Format("20060102-150405.000000")
	}
	return time.Now().UTC().Format("20060102-150405.000") + "-" + hex.EncodeToString(suffix)
}

func isSafeBackupID(id string) bool {
	if id == "" || id == "." || id == ".." || len(id) > 128 {
		return false
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
		default:
			return false
		}
	}
	return true
}

func (m *Manager) backupPath(id string) string {
	return filepath.Join(m.backupDir(), id+".json")
}

func writeBackupFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".backup-*")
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
	return os.Chmod(path, 0o600)
}

func (m *Manager) addBackup(kind, filename, source, reason string, content []byte) (*BackupMeta, error) {
	if len(content) == 0 {
		return nil, errors.New("cannot back up empty content")
	}
	meta := BackupMeta{
		ID:        newBackupID(),
		Kind:      kind,
		Filename:  filename,
		Source:    source,
		Reason:    reason,
		CreatedAt: time.Now().UTC(),
		Size:      len(content),
		SHA256:    configsource.ContentSHA256(content),
	}
	record := BackupRecord{BackupMeta: meta, Content: string(content)}
	buf, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := writeBackupFile(m.backupPath(meta.ID), buf); err != nil {
		return nil, err
	}
	m.pruneBackups()
	return &meta, nil
}

func (m *Manager) pruneBackups() {
	entries, err := os.ReadDir(m.backupDir())
	if err != nil {
		return
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		names = append(names, entry.Name())
	}
	if len(names) <= maxBackupFiles {
		return
	}
	sort.Strings(names)
	for _, name := range names[:len(names)-maxBackupFiles] {
		_ = os.Remove(filepath.Join(m.backupDir(), name))
	}
}

// ListBackups returns backup metadata sorted newest first.
func (m *Manager) ListBackups() ([]BackupMeta, error) {
	entries, err := os.ReadDir(m.backupDir())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []BackupMeta{}, nil
		}
		return nil, err
	}
	result := make([]BackupMeta, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !isSafeBackupID(id) {
			continue
		}
		buf, readErr := os.ReadFile(filepath.Join(m.backupDir(), entry.Name()))
		if readErr != nil {
			continue
		}
		var record BackupRecord
		if err := json.Unmarshal(buf, &record); err != nil {
			continue
		}
		if record.ID == "" {
			record.ID = id
		}
		result = append(result, record.BackupMeta)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID > result[j].ID
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result, nil
}

// GetBackup returns a complete backup record.
func (m *Manager) GetBackup(id string) (*BackupRecord, error) {
	if !isSafeBackupID(id) {
		return nil, fmt.Errorf("invalid backup id %q", id)
	}
	buf, err := os.ReadFile(m.backupPath(id))
	if err != nil {
		return nil, err
	}
	var record BackupRecord
	if err := json.Unmarshal(buf, &record); err != nil {
		return nil, err
	}
	if record.ID == "" {
		record.ID = id
	}
	return &record, nil
}

// DeleteBackup removes a backup file.
func (m *Manager) DeleteBackup(id string) error {
	if !isSafeBackupID(id) {
		return fmt.Errorf("invalid backup id %q", id)
	}
	err := os.Remove(m.backupPath(id))
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("backup %q not found", id)
	}
	return err
}

func (m *Manager) backupServiceFile(reason, source string) {
	data, err := os.ReadFile(m.servicePath)
	if err != nil || len(data) == 0 {
		return
	}
	if _, err := m.addBackup(BackupKindServiceConfig, ServiceFileName, source, reason, data); err != nil {
		log.Warnln("[Backup] snapshot service.yaml failed: %s", err.Error())
	}
}

func (m *Manager) backupBeforeActiveSourceChange(reason, target string) {
	m.backupServiceFile(reason, target)
	svc := m.Service()
	if svc == nil {
		return
	}
	src, ok := svc.ActiveSource()
	if !ok || src.Type != config.ConfigSourceLocal {
		return
	}
	resolved := config.ResolveSourcePath(m.homeDir, src.Path)
	data, err := os.ReadFile(resolved)
	if err != nil || len(data) == 0 {
		return
	}
	if _, err := m.addBackup(BackupKindConfigSource, filepath.Base(resolved), src.Name, reason, data); err != nil {
		log.Warnln("[Backup] snapshot config source %q before %s failed: %s", src.Name, reason, err.Error())
	}
}

func (m *Manager) backupBeforeActivate(target string) {
	m.backupBeforeActiveSourceChange("before-activate", target)
}

// BackupBeforeReload snapshots the current service config and active local
// config source before a manual reload of the active source.
func (m *Manager) BackupBeforeReload() {
	svc := m.Service()
	if svc == nil {
		return
	}
	m.backupBeforeActiveSourceChange("before-reload", svc.ActiveConfigSource)
}

// CreateLocalBackups snapshots the default local Clash config and service.yaml.
func (m *Manager) CreateLocalBackups(reason string) ([]BackupMeta, error) {
	if strings.TrimSpace(reason) == "" {
		reason = "manual"
	}
	created := make([]BackupMeta, 0, 2)
	if data, err := os.ReadFile(m.defaultLocalPath); err == nil {
		meta, backupErr := m.addBackup(BackupKindClashConfig, filepath.Base(m.defaultLocalPath), "", reason, data)
		if backupErr != nil {
			return nil, backupErr
		}
		created = append(created, *meta)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if data, err := os.ReadFile(m.servicePath); err == nil {
		meta, backupErr := m.addBackup(BackupKindServiceConfig, ServiceFileName, "", reason, data)
		if backupErr != nil {
			return nil, backupErr
		}
		created = append(created, *meta)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(created) == 0 {
		return nil, errors.New("no local configuration files found to back up")
	}
	return created, nil
}

func (m *Manager) restoreFileContent(ctx context.Context, rec *BackupRecord, target, sourceName string) (bool, error) {
	data := []byte(rec.Content)
	if err := m.validateClashYAML(data); err != nil {
		return false, err
	}
	if !C.Path.IsSafePath(target) {
		return false, C.Path.ErrNotSafePath(target)
	}
	oldData, oldErr := os.ReadFile(target)
	if oldErr != nil && !errors.Is(oldErr, os.ErrNotExist) {
		return false, fmt.Errorf("read restore target %s: %w", target, oldErr)
	}
	if oldErr == nil && len(oldData) > 0 {
		kind := BackupKindClashConfig
		if sourceName != "" {
			kind = BackupKindConfigSource
		}
		if _, err := m.addBackup(kind, filepath.Base(target), sourceName, "before-restore", oldData); err != nil {
			log.Warnln("[Backup] snapshot before restore failed: %s", err.Error())
		}
	}
	restoreSrc := config.ConfigSource{Name: sourceName, Type: config.ConfigSourceLocal, Path: target}
	if restoreSrc.Name == "" {
		restoreSrc.Name = "local"
	}
	if err := configsource.WriteLocal(m.homeDir, restoreSrc, data); err != nil {
		return false, err
	}
	rollback := func() {
		if oldErr == nil {
			_ = configsource.WriteLocal(m.homeDir, restoreSrc, oldData)
		} else {
			_ = os.Remove(target)
		}
	}
	svc := m.Service()
	if svc != nil && !m.explicit {
		applySource := ""
		if sourceName != "" {
			if svc.ActiveConfigSource == sourceName {
				applySource = sourceName
			}
		} else if src, ok := svc.ActiveSource(); ok && src.Type == config.ConfigSourceLocal {
			if config.ResolveSourcePath(m.homeDir, src.Path) == target {
				applySource = src.Name
			}
		}
		if applySource != "" {
			if err := m.RefreshSource(ctx, applySource); err != nil {
				rollback()
				return false, err
			}
			return true, nil
		}
	}
	if sourceName != "" {
		_ = configsource.WriteSourceState(m.homeDir, sourceName, data)
		m.clearError(sourceName)
	}
	return false, nil
}

// RestoreBackup restores a stored backup. Service config backups are validated
// and reapplied; local Clash config/source backups are written back and applied
// when they belong to the active local source.
func (m *Manager) RestoreBackup(ctx context.Context, id string) (*BackupMeta, bool, error) {
	rec, err := m.GetBackup(id)
	if err != nil {
		return nil, false, err
	}
	switch rec.Kind {
	case BackupKindServiceConfig:
		svc := config.DefaultServiceConfig()
		if err := yaml.Unmarshal([]byte(rec.Content), svc); err != nil {
			return nil, false, fmt.Errorf("decode service backup: %w", err)
		}
		if err := svc.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
			return nil, false, err
		}
		m.backupServiceFile("before-restore", rec.Source)
		if err := m.UpdateServiceConfigAndApply(ctx, svc, true); err != nil {
			return nil, false, err
		}
		return &rec.BackupMeta, true, nil
	case BackupKindClashConfig:
		applied, err := m.restoreFileContent(ctx, rec, m.defaultLocalPath, "")
		if err != nil {
			return nil, false, err
		}
		return &rec.BackupMeta, applied, nil
	case BackupKindConfigSource:
		if strings.TrimSpace(rec.Source) == "" {
			return nil, false, errors.New("config-source backup is missing source name")
		}
		src, err := m.sourceConfig(rec.Source)
		if err != nil {
			return nil, false, err
		}
		if src.Type != config.ConfigSourceLocal {
			return nil, false, fmt.Errorf("config source %q is remote; only local source backups can be restored", rec.Source)
		}
		target := config.ResolveSourcePath(m.homeDir, src.Path)
		applied, err := m.restoreFileContent(ctx, rec, target, rec.Source)
		if err != nil {
			return nil, false, err
		}
		return &rec.BackupMeta, applied, nil
	default:
		return nil, false, fmt.Errorf("unsupported backup kind %q", rec.Kind)
	}
}

// ImportBackup validates and stores an imported backup JSON wrapper.
func (m *Manager) ImportBackup(imp BackupImport) (*BackupMeta, error) {
	content := []byte(imp.Content)
	if len(content) == 0 {
		return nil, errors.New("backup content is empty")
	}
	kind := strings.ToLower(strings.TrimSpace(imp.Kind))
	filename := strings.TrimSpace(imp.Filename)
	if kind == "" {
		if strings.EqualFold(filepath.Base(filename), ServiceFileName) {
			kind = BackupKindServiceConfig
		} else {
			kind = BackupKindClashConfig
		}
	}
	switch kind {
	case BackupKindServiceConfig:
		svc := config.DefaultServiceConfig()
		if err := yaml.Unmarshal(content, svc); err != nil {
			return nil, fmt.Errorf("decode service backup: %w", err)
		}
		if err := svc.NormalizeAndValidate(m.homeDir, m.defaultLocalPath); err != nil {
			return nil, err
		}
		return m.addBackup(kind, ServiceFileName, imp.Source, "imported", content)
	case BackupKindClashConfig:
		if err := m.validateClashYAML(content); err != nil {
			return nil, err
		}
		if filename == "" {
			filename = C.DefaultConfigFileName
		}
		filename = filepath.Base(filename)
		return m.addBackup(kind, filename, "", "imported", content)
	case BackupKindConfigSource:
		source := strings.TrimSpace(imp.Source)
		if source == "" {
			return nil, errors.New("config-source backup requires source name")
		}
		if err := m.validateClashYAML(content); err != nil {
			return nil, err
		}
		if filename == "" {
			if src, err := m.sourceConfig(source); err == nil && src.Type == config.ConfigSourceLocal {
				filename = filepath.Base(config.ResolveSourcePath(m.homeDir, src.Path))
			} else {
				filename = source + ".yaml"
			}
		} else {
			filename = filepath.Base(filename)
		}
		return m.addBackup(kind, filename, source, "imported", content)
	default:
		return nil, fmt.Errorf("unsupported backup kind %q (use service-config, clash-config or config-source)", kind)
	}
}
