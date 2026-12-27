package route

import (
	"context"
	"fmt"
	"strings"

	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/tunnel"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/samber/lo"
)

func proxyProviderRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getProviders)
	r.Get("/config/{providerName}", getProxyProviderConfig)
	r.Put("/config/{providerName}", updateProxyProviderConfig)

	r.Route("/{providerName}", func(r chi.Router) {
		r.Use(parseProviderName, findProviderByName)
		r.Get("/", getProvider)
		r.Put("/", updateProvider)
		r.Get("/healthcheck", healthCheckProvider)
		r.Mount("/", proxyProviderProxyRouter())
	})
	return r
}

func getProxyProviderConfig(w http.ResponseWriter, r *http.Request) {
	handleProviderConfigGet(w, r, "proxy", getEscapeParam(r, "providerName"))
}

func updateProxyProviderConfig(w http.ResponseWriter, r *http.Request) {
	handleProviderConfigUpdate(w, r, "proxy", getEscapeParam(r, "providerName"))
}

func handleProviderConfigGet(w http.ResponseWriter, r *http.Request, kind, name string) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	info, err := m.GetProviderConfig(kind, name)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, info)
}

type providerConfigUpdateRequest struct {
	Config map[string]any `json:"config"`
}

func handleProviderConfigUpdate(w http.ResponseWriter, r *http.Request, kind, name string) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var req providerConfigUpdateRequest
	if err := render.DecodeJSON(r.Body, &req); err != nil || req.Config == nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	info, applied, err := m.UpdateProviderConfig(r.Context(), kind, name, req.Config)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "provider", "provider.config.update", kind+"/"+name, "更新 Provider 配置失败", err)
		return
	}
	recordAudit(r, "provider", "provider.config.update", kind+"/"+name, fmt.Sprintf("更新 Provider 配置并%s应用", map[bool]string{true: "", false: "暂不"}[applied]), nil)
	render.JSON(w, r, render.M{
		"status":  "ok",
		"applied": applied,
		"source":  info,
	})
}

func proxyProviderProxyRouter() http.Handler {
	r := chi.NewRouter()
	r.Route("/{name}", func(r chi.Router) {
		r.Use(parseProxyName, findProviderProxyByName)
		r.Get("/", getProxy)
		r.Get("/healthcheck", getProxyDelay)
	})
	return r
}

func getProviders(w http.ResponseWriter, r *http.Request) {
	providers := tunnel.Providers()
	render.JSON(w, r, render.M{
		"providers": providers,
	})
}

func getProvider(w http.ResponseWriter, r *http.Request) {
	provider := r.Context().Value(CtxKeyProvider).(P.ProxyProvider)
	render.JSON(w, r, provider)
}

func updateProvider(w http.ResponseWriter, r *http.Request) {
	provider := r.Context().Value(CtxKeyProvider).(P.ProxyProvider)
	name := provider.Name()
	if err := provider.Update(); err != nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "provider", "provider.update", "proxy/"+name, "更新代理 Provider 失败", err)
		return
	}
	recordAudit(r, "provider", "provider.update", "proxy/"+name, "更新代理 Provider", nil)
	render.NoContent(w, r)
}

func healthCheckProvider(w http.ResponseWriter, r *http.Request) {
	provider := r.Context().Value(CtxKeyProvider).(P.ProxyProvider)
	provider.HealthCheck()
	render.NoContent(w, r)
}

func parseProviderName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := getEscapeParam(r, "providerName")
		ctx := context.WithValue(r.Context(), CtxKeyProviderName, name)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func findProviderByName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.Context().Value(CtxKeyProviderName).(string)
		providers := tunnel.Providers()
		provider, exist := providers[name]
		if !exist {
			render.Status(r, http.StatusNotFound)
			render.JSON(w, r, ErrNotFound)
			return
		}

		ctx := context.WithValue(r.Context(), CtxKeyProvider, provider)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func findProviderProxyByName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var (
			name = r.Context().Value(CtxKeyProxyName).(string)
			pd   = r.Context().Value(CtxKeyProvider).(P.ProxyProvider)
		)
		proxy, exist := lo.Find(pd.Proxies(), func(proxy C.Proxy) bool {
			return proxy.Name() == name
		})

		if !exist {
			render.Status(r, http.StatusNotFound)
			render.JSON(w, r, ErrNotFound)
			return
		}

		ctx := context.WithValue(r.Context(), CtxKeyProxy, proxy)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func ruleProviderRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getRuleProviders)
	r.Get("/config/{name}", getRuleProviderConfig)
	r.Put("/config/{name}", updateRuleProviderConfig)
	r.Route("/{name}", func(r chi.Router) {
		r.Use(parseRuleProviderName, findRuleProviderByName)
		r.Put("/", updateRuleProvider)
	})
	return r
}

func getRuleProviderConfig(w http.ResponseWriter, r *http.Request) {
	handleProviderConfigGet(w, r, "rule", getEscapeParam(r, "name"))
}

func updateRuleProviderConfig(w http.ResponseWriter, r *http.Request) {
	handleProviderConfigUpdate(w, r, "rule", getEscapeParam(r, "name"))
}

func getRuleProviders(w http.ResponseWriter, r *http.Request) {
	ruleProviders := tunnel.RuleProviders()
	render.JSON(w, r, render.M{
		"providers": ruleProviders,
	})
}

func updateRuleProvider(w http.ResponseWriter, r *http.Request) {
	provider := r.Context().Value(CtxKeyProvider).(P.RuleProvider)
	name := provider.Name()
	if err := provider.Update(); err != nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "provider", "provider.update", "rule/"+name, "更新规则 Provider 失败", err)
		return
	}
	recordAudit(r, "provider", "provider.update", "rule/"+name, "更新规则 Provider", nil)
	render.NoContent(w, r)
}

func parseRuleProviderName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := getEscapeParam(r, "name")
		ctx := context.WithValue(r.Context(), CtxKeyProviderName, name)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func findRuleProviderByName(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := r.Context().Value(CtxKeyProviderName).(string)
		providers := tunnel.RuleProviders()
		provider, exist := providers[name]
		if !exist {
			render.Status(r, http.StatusNotFound)
			render.JSON(w, r, ErrNotFound)
			return
		}

		ctx := context.WithValue(r.Context(), CtxKeyProvider, provider)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
