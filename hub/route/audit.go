package route

import (
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"

	"github.com/metacubex/mihomo/hub/audit"
	"github.com/metacubex/mihomo/hub/configmanager"
)

var (
	routeAuditMu   sync.Mutex
	routeAuditPath string
	routeAudit     *audit.Store
)

func currentAuditStore() *audit.Store {
	path := ""
	if m := configmanager.Current(); m != nil && m.HomeDir() != "" {
		path = filepath.Join(m.HomeDir(), "audit.jsonl")
	}
	routeAuditMu.Lock()
	defer routeAuditMu.Unlock()
	if routeAudit != nil && routeAuditPath == path {
		return routeAudit
	}
	store, err := audit.Open(path)
	if err != nil {
		store = audit.NewStore()
	}
	routeAuditPath = path
	routeAudit = store
	return routeAudit
}

func recordAudit(r *http.Request, category, action, target, detail string, err error) {
	entry := audit.Entry{
		Category: category,
		Action:   action,
		Target:   target,
		Detail:   detail,
		Result:   "ok",
	}
	if r != nil {
		entry.Method = r.Method
		if r.URL != nil {
			entry.Path = r.URL.Path
		}
		entry.RemoteAddr = r.RemoteAddr
	}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	currentAuditStore().Record(entry)
}

func recordAuditSince(r *http.Request, start time.Time, category, action, target, detail string, err error) {
	entry := audit.Entry{
		Category:   category,
		Action:     action,
		Target:     target,
		Detail:     detail,
		Result:     "ok",
		DurationMs: time.Since(start).Milliseconds(),
	}
	if r != nil {
		entry.Method = r.Method
		if r.URL != nil {
			entry.Path = r.URL.Path
		}
		entry.RemoteAddr = r.RemoteAddr
	}
	if err != nil {
		entry.Result = "error"
		entry.Error = err.Error()
	}
	currentAuditStore().Record(entry)
}

func getAuditLog(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if value := strings.TrimSpace(r.URL.Query().Get("limit")); value != "" {
		if parsed, err := strconv.Atoi(value); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 500 {
		limit = 500
	}
	filter := audit.Filter{
		Category: strings.TrimSpace(r.URL.Query().Get("category")),
		Action:   strings.TrimSpace(r.URL.Query().Get("action")),
		Result:   strings.TrimSpace(r.URL.Query().Get("result")),
		Query:    strings.TrimSpace(r.URL.Query().Get("query")),
	}
	store := currentAuditStore()
	entries, total := store.List(limit, filter)
	render.JSON(w, r, render.M{
		"entries":   entries,
		"total":     total,
		"limit":     limit,
		"persisted": store.FilePath() != "",
	})
}
