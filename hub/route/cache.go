package route

import (
	"github.com/metacubex/mihomo/component/resolver"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

func cacheRouter() http.Handler {
	r := chi.NewRouter()
	r.Post("/fakeip/flush", flushFakeIPPool)
	r.Post("/dns/flush", flushDnsCache)
	return r
}

func flushFakeIPPool(w http.ResponseWriter, r *http.Request) {
	err := resolver.FlushFakeIP()
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "maintenance", "cache.flush", "fake-ip", "清空 Fake-IP 缓存失败", err)
		return
	}
	recordAudit(r, "maintenance", "cache.flush", "fake-ip", "清空 Fake-IP 缓存", nil)
	render.NoContent(w, r)
}

func flushDnsCache(w http.ResponseWriter, r *http.Request) {
	resolver.ClearCache()
	recordAudit(r, "maintenance", "cache.flush", "dns", "清空 DNS 缓存", nil)
	render.NoContent(w, r)
}
