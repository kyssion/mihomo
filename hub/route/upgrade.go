package route

import (
	"github.com/metacubex/mihomo/component/updater"
	"github.com/metacubex/mihomo/log"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

func upgradeRouter() http.Handler {
	r := chi.NewRouter()
	r.Post("/ui", updateUI)
	if !embedMode { // disallow update geo in embed mode
		// /configs/geo is the primary Geo update endpoint used by the dashboard.
		// /upgrade/geo is kept as a legacy-compatible alias for older clients.
		r.Post("/geo", updateGeoDatabases)
	}
	return r
}

func updateUI(w http.ResponseWriter, r *http.Request) {
	err := updater.DefaultUiUpdater.DownloadUI()
	if err != nil {
		log.Warnln("%s", err)
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "maintenance", "maintenance.ui-update", "external-ui", "更新外部 UI 失败", err)
		return
	}
	recordAudit(r, "maintenance", "maintenance.ui-update", "external-ui", "更新外部 UI 文件", nil)

	render.JSON(w, r, render.M{"status": "ok"})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}
