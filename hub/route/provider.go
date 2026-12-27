package route

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/utils"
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
	query := r.URL.Query()
	urlValue := strings.TrimSpace(query.Get("url"))
	timeoutValue := strings.TrimSpace(query.Get("timeout"))
	expectedValue := strings.TrimSpace(query.Get("expected"))
	if urlValue == "" && timeoutValue == "" && expectedValue == "" {
		provider.HealthCheck()
		render.NoContent(w, r)
		return
	}

	timeout := int64(5000)
	if timeoutValue != "" {
		parsed, err := strconv.ParseInt(timeoutValue, 10, 32)
		if err != nil || parsed <= 0 {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, newError("timeout must be a positive integer in milliseconds"))
			return
		}
		timeout = parsed
	}
	expectedStatus, err := utils.NewUnsignedRanges[uint16](expectedValue)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("invalid expected status"))
		return
	}
	if urlValue == "" {
		urlValue = strings.TrimSpace(provider.HealthCheckURL())
	}
	if urlValue == "" {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("url is required"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), time.Millisecond*time.Duration(timeout))
	defer cancel()
	proxies := provider.Proxies()
	results := make(map[string]uint16, len(proxies))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 10)
	for _, proxy := range proxies {
		proxy := proxy
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			delay, testErr := proxy.URLTest(ctx, urlValue, expectedStatus)
			if testErr == nil && delay > 0 {
				mu.Lock()
				results[proxy.Name()] = delay
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	render.JSON(w, r, render.M{
		"results": results,
		"total":   len(proxies),
		"success": len(results),
	})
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
