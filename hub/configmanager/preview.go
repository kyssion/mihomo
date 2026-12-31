package configmanager

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/component/configsource"
	"github.com/metacubex/mihomo/config"
)

var ErrPreviewExpired = errors.New("配置或预览已变化、过期或已使用，请重新预览")

const (
	previewTTL      = 5 * time.Minute
	maxPreviews     = 8
	maxPreviewBytes = 64 << 20
)

// A preview belongs to a single confirmation. Both service and lastRaw are
// immutable snapshots replaced on writes. Keep the bytes out of API responses.
type preview struct {
	id, kind, target string
	expires          time.Time
	service          *config.ServiceConfig
	current          *config.RawConfig
	data             []byte
	meta             configsource.RemoteMeta
	fallback         error
}

func (m *Manager) storePreview(p *preview) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.service != p.service || m.lastRaw != p.current {
		return "", ErrPreviewExpired
	}
	if len(p.data) > maxPreviewBytes {
		return "", errors.New("配置超过预览快照大小上限")
	}
	total := len(p.data)
	for _, old := range m.previews {
		total += len(old.data)
	}
	for len(m.previews) >= maxPreviews || total > maxPreviewBytes {
		total -= len(m.previews[0].data)
		m.removePreviewLocked(0)
	}
	p.id = utils.NewUUIDV4().String()
	p.expires = time.Now().Add(previewTTL)
	m.previews = append(m.previews, p)
	if m.previewTimer == nil {
		m.previewTimer = time.AfterFunc(previewTTL, m.expirePreviews)
	}
	return p.id, nil
}

func (m *Manager) removePreviewLocked(i int) {
	copy(m.previews[i:], m.previews[i+1:])
	m.previews[len(m.previews)-1] = nil
	m.previews = m.previews[:len(m.previews)-1]
}

func (m *Manager) expirePreviews() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for len(m.previews) > 0 {
		if left := time.Until(m.previews[0].expires); left > 0 {
			m.previewTimer.Reset(left)
			return
		}
		m.removePreviewLocked(0)
	}
	m.previewTimer = nil
}

func (m *Manager) takePreview(id, kind, target string) (*preview, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, p := range m.previews {
		if p.id != id {
			continue
		}
		if p.kind != kind || p.target != target {
			return nil, ErrPreviewExpired
		}
		m.removePreviewLocked(i)
		if !time.Now().Before(p.expires) || p.service != m.service || p.current != m.lastRaw {
			return nil, ErrPreviewExpired
		}
		return p, nil
	}
	return nil, ErrPreviewExpired
}

// Use the exact remote bytes shown in the preview. For local files reject
// concurrent edits rather than applying data that no longer matches disk.
func (m *Manager) readSource(ctx context.Context, src *config.ConfigSource, id string, allowFallback, fresh bool) (*preview, error) {
	if id != "" {
		p, err := m.takePreview(id, "source", src.Name)
		if err != nil {
			return nil, err
		}
		if src.Type == config.ConfigSourceLocal {
			data, err := configsource.ReadLocal(m.homeDir, *src)
			if err != nil || !bytes.Equal(data, p.data) {
				return nil, ErrPreviewExpired
			}
		}
		if !allowFallback && p.fallback != nil {
			return nil, p.fallback
		}
		return p, nil
	}
	p := &preview{kind: "source", target: src.Name}
	switch src.Type {
	case config.ConfigSourceLocal:
		data, err := configsource.ReadLocal(m.homeDir, *src)
		if err != nil {
			return nil, err
		}
		p.data = data
	case config.ConfigSourceRemote:
		fetch := configsource.FetchRemote
		if fresh {
			fetch = configsource.FetchRemoteFresh
		}
		res, err := fetch(ctx, m.homeDir, *src)
		if err != nil {
			if !allowFallback {
				return nil, err
			}
			data, meta, cacheErr := configsource.ReadRemoteCacheForURL(m.homeDir, src.Name, src.URL)
			if cacheErr != nil {
				return nil, err
			}
			p.data, p.meta, p.fallback = data, meta, err
		} else {
			p.data, p.meta = res.Data, res.Meta
		}
	default:
		return nil, fmt.Errorf("unsupported config source type %q", src.Type)
	}
	return p, nil
}

// ApplyTemporary serializes temporary YAML/file loads with source changes.
func (m *Manager) ApplyTemporary(id, path string, data []byte, apply Applier) error {
	m.serviceMu.Lock()
	defer m.serviceMu.Unlock()
	m.applyMu.Lock()
	defer m.applyMu.Unlock()
	if id != "" {
		kind := "payload"
		if path != "" {
			kind = "path"
		}
		p, err := m.takePreview(id, kind, path)
		if err != nil {
			return err
		}
		if !bytes.Equal(data, p.data) {
			return ErrPreviewExpired
		}
		data = p.data
	}
	svc := m.Service()
	if err := apply(data, svc); err != nil {
		return err
	}
	m.rememberResolved(data, svc)
	m.mu.Lock()
	m.resolveOnResume = false
	m.mu.Unlock()
	return nil
}
