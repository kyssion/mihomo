package route

import (
	"bytes"
	"encoding/json"
	"strconv"
	"time"

	"github.com/metacubex/mihomo/tunnel/statistic"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

func connectionRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getConnections)
	r.Get("/history", getConnectionHistory)
	r.Delete("/", closeAllConnections)
	r.Delete("/{id}", closeConnection)
	return r
}

func getConnectionHistory(w http.ResponseWriter, r *http.Request) {
	limit := 50
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 200 {
		limit = 200
	}
	render.JSON(w, r, render.M{
		"connections": statistic.DefaultManager.RecentlyClosed(limit),
		"limit":       limit,
	})
}

func getConnections(w http.ResponseWriter, r *http.Request) {
	intervalStr := r.URL.Query().Get("interval")
	interval := 1000
	if intervalStr != "" {
		t, err := strconv.Atoi(intervalStr)
		if err != nil || t <= 0 || t > 3600000 {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, newError("interval must be between 1 and 3600000 milliseconds"))
			return
		}
		interval = t
	}
	if !(r.Header.Get("Upgrade") == "websocket") {
		snapshot := statistic.DefaultManager.Snapshot()
		render.JSON(w, r, snapshot)
		return
	}

	conn, _, err := wsUpgrade(r, w)
	if err != nil {
		return
	}

	buf := &bytes.Buffer{}
	sendSnapshot := func() error {
		buf.Reset()
		snapshot := statistic.DefaultManager.Snapshot()
		if err := json.NewEncoder(buf).Encode(snapshot); err != nil {
			return err
		}

		return wsWriteServerText(conn, buf.Bytes())
	}

	if err := sendSnapshot(); err != nil {
		return
	}

	tick := time.NewTicker(time.Millisecond * time.Duration(interval))
	defer tick.Stop()
	for range tick.C {
		if err := sendSnapshot(); err != nil {
			break
		}
	}
}

func closeConnection(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if c := statistic.DefaultManager.Get(id); c != nil {
		_ = c.Close()
	}
	render.NoContent(w, r)
}

func connectionRuleLabel(info *statistic.TrackerInfo) string {
	if info == nil || info.Rule == "" {
		return ""
	}
	if info.RulePayload != "" {
		return info.Rule + "(" + info.RulePayload + ")"
	}
	return info.Rule
}

func connectionMatchesProxy(info *statistic.TrackerInfo, proxy string) bool {
	if info == nil {
		return false
	}
	for _, chain := range info.Chain {
		if chain == proxy {
			return true
		}
	}
	return false
}

func closeAllActiveConnections() {
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		_ = c.Close()
		return true
	})
}

func closeGroupConnections(proxy string) {
	if proxy == "" {
		return
	}
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		if connectionMatchesProxy(c.Info(), proxy) {
			_ = c.Close()
		}
		return true
	})
}

func closeAllConnections(w http.ResponseWriter, r *http.Request) {
	proxyFilter := r.URL.Query().Get("proxy")
	ruleFilter := r.URL.Query().Get("rule")
	if proxyFilter == "" && ruleFilter == "" {
		closeAllActiveConnections()
		render.NoContent(w, r)
		return
	}
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		info := c.Info()
		if proxyFilter != "" && !connectionMatchesProxy(info, proxyFilter) {
			return true
		}
		if ruleFilter != "" && connectionRuleLabel(info) != ruleFilter {
			return true
		}
		_ = c.Close()
		return true
	})
	render.NoContent(w, r)
}
