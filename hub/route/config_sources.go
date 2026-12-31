package route

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"reflect"
	"strings"
	"time"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"

	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/hub/configmanager"
	LC "github.com/metacubex/mihomo/listener/config"
)

type serviceConfigUpdate struct {
	ExternalController            *string         `json:"external-controller"`
	ExternalControllerRoutingMark *int            `json:"external-controller-routing-mark"`
	ExternalControllerPipe        *string         `json:"external-controller-pipe"`
	ExternalControllerUnix        *string         `json:"external-controller-unix"`
	ExternalControllerTLS         *string         `json:"external-controller-tls"`
	ExternalControllerCors        *config.RawCors `json:"external-controller-cors"`
	ExternalUI                    *string         `json:"external-ui"`
	ExternalUIURL                 *string         `json:"external-ui-url"`
	ExternalUIName                *string         `json:"external-ui-name"`
	ExternalDohServer             *string         `json:"external-doh-server"`
	Secret                        *string         `json:"secret"`
	TLS                           *config.RawTLS  `json:"tls"`
}

type serviceOverridesUpdate struct {
	DNS               *config.RawDNS          `json:"dns"`
	Sniffer           *config.RawSniffer      `json:"sniffer"`
	UnifiedDelay      *bool                   `json:"unified-delay"`
	RoutingMark       *int                    `json:"routing-mark"`
	InboundTfo        *bool                   `json:"inbound-tfo"`
	InboundMPTCP      *bool                   `json:"inbound-mptcp"`
	Authentication    *[]string               `json:"authentication"`
	GlobalUA          *string                 `json:"global-ua"`
	ETagSupport       *bool                   `json:"etag-support"`
	KeepAliveIdle     *int                    `json:"keep-alive-idle"`
	KeepAliveInterval *int                    `json:"keep-alive-interval"`
	DisableKeepAlive  *bool                   `json:"disable-keep-alive"`
	GeoAutoUpdate     *bool                   `json:"geo-auto-update"`
	GeoUpdateInterval *int                    `json:"geo-update-interval"`
	GeodataMode       *bool                   `json:"geodata-mode"`
	GeodataLoader     *string                 `json:"geodata-loader"`
	GeositeMatcher    *string                 `json:"geosite-matcher"`
	Profile           *config.RawProfile      `json:"profile"`
	GeoXUrl           *config.RawGeoXUrl      `json:"geox-url"`
	Experimental      *config.RawExperimental `json:"experimental"`
	NTP               *config.RawNTP          `json:"ntp"`
	IPTables          *config.RawIPTables     `json:"iptables"`
	Hosts             *map[string]any         `json:"hosts"`
	Listeners         *[]map[string]any       `json:"listeners"`
	Tunnels           *[]LC.Tunnel            `json:"tunnels"`
	Reset             []string                `json:"reset"`
	Apply             *bool                   `json:"apply"`
}

func serviceRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getServiceConfig)
	r.Put("/", updateServiceConfig)
	r.Patch("/", patchServiceConfigOverrides)
	return r
}

func configSourceRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getConfigSources)
	r.Post("/test", testConfigSource)
	r.Route("/{name}", func(r chi.Router) {
		r.Put("/", updateConfigSource)
		r.Delete("/", deleteConfigSource)
		r.Post("/activate", activateConfigSource)
		r.Post("/refresh", refreshConfigSource)
		r.Get("/content", getConfigSourceContent)
		r.Put("/content", updateConfigSourceContent)
		r.Post("/rename", renameConfigSource)
	})
	return r
}

func getServiceConfig(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	svc := m.Service()
	if svc == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("service config is not initialized"))
		return
	}
	render.JSON(w, r, render.M{
		"service":          svc,
		"effective":        effectiveServiceSections(m.EffectiveRaw()),
		"active":           svc.ActiveConfigSource,
		"current":          m.CurrentSource(),
		"explicit":         m.IsExplicit(),
		"home-dir":         m.HomeDir(),
		"service-path":     m.ServicePath(),
		"default-local":    m.DefaultLocalPath(),
		"sources":          m.SourcesStatus(),
		"restart-required": true,
	})
}

func effectiveServiceSections(raw *config.RawConfig) render.M {
	if raw == nil {
		return render.M{}
	}
	return render.M{
		"dns":                 raw.DNS,
		"sniffer":             raw.Sniffer,
		"hosts":               raw.Hosts,
		"listeners":           raw.Listeners,
		"tunnels":             raw.Tunnels,
		"iptables":            raw.IPTables,
		"ntp":                 raw.NTP,
		"geox-url":            raw.GeoXUrl,
		"experimental":        raw.Experimental,
		"profile":             raw.Profile,
		"unified-delay":       raw.UnifiedDelay,
		"routing-mark":        raw.RoutingMark,
		"inbound-tfo":         raw.InboundTfo,
		"inbound-mptcp":       raw.InboundMPTCP,
		"authentication":      raw.Authentication,
		"global-ua":           raw.GlobalUA,
		"etag-support":        raw.ETagSupport,
		"keep-alive-idle":     raw.KeepAliveIdle,
		"keep-alive-interval": raw.KeepAliveInterval,
		"disable-keep-alive":  raw.DisableKeepAlive,
		"geo-auto-update":     raw.GeoAutoUpdate,
		"geo-update-interval": raw.GeoUpdateInterval,
		"geodata-mode":        raw.GeodataMode,
		"geodata-loader":      raw.GeodataLoader,
		"geosite-matcher":     raw.GeositeMatcher,
		"mode":                raw.Mode,
		"log-level":           raw.LogLevel,
		"ipv6":                raw.IPv6,
		"tcp-concurrent":      raw.TCPConcurrent,
		"find-process-mode":   raw.FindProcessMode,
		"interface-name":      raw.Interface,
		"sniffer-enabled":     raw.Sniffer.Enable,
	}
}

// normalizeJSONNumbers converts whole JSON float64 values into ints so generic
// listener maps can be decoded by the kernel's inbound option decoder, which
// expects integer ports.
func normalizeJSONNumbers(value any) any {
	switch typed := value.(type) {
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) && math.Trunc(typed) == typed {
			return int(typed)
		}
		return typed
	case map[string]any:
		for key, item := range typed {
			typed[key] = normalizeJSONNumbers(item)
		}
		return typed
	case []any:
		for index, item := range typed {
			typed[index] = normalizeJSONNumbers(item)
		}
		return typed
	default:
		return value
	}
}

func validateServiceOverrides(update *serviceOverridesUpdate) error {
	if update == nil {
		return errors.New("nil service override request")
	}
	if update.RoutingMark != nil && (*update.RoutingMark < 0 || *update.RoutingMark > 4294967295) {
		return errors.New("routing-mark must be between 0 and 4294967295")
	}
	if update.KeepAliveIdle != nil && (*update.KeepAliveIdle < 0 || *update.KeepAliveIdle > 2147483647) {
		return errors.New("keep-alive-idle must be between 0 and 2147483647")
	}
	if update.KeepAliveInterval != nil && (*update.KeepAliveInterval < 0 || *update.KeepAliveInterval > 2147483647) {
		return errors.New("keep-alive-interval must be between 0 and 2147483647")
	}
	if update.GeoUpdateInterval != nil && (*update.GeoUpdateInterval < 1 || *update.GeoUpdateInterval > 2147483647) {
		return errors.New("geo-update-interval must be between 1 and 2147483647")
	}
	if update.DNS != nil {
		if update.DNS.IPv6Timeout > 4294967295 {
			return errors.New("dns.ipv6-timeout is out of range")
		}
		if update.DNS.FakeIPTTL < 0 || update.DNS.FakeIPTTL > 2147483647 {
			return errors.New("dns.fake-ip-ttl must be between 0 and 2147483647")
		}
		if update.DNS.ListenRoutingMark < 0 || update.DNS.ListenRoutingMark > 4294967295 {
			return errors.New("dns.listen-routing-mark must be between 0 and 4294967295")
		}
		if update.DNS.CacheMaxSize < 0 || update.DNS.CacheMaxSize > 2147483647 {
			return errors.New("dns.cache-max-size must be between 0 and 2147483647")
		}
	}
	if update.NTP != nil {
		if update.NTP.Port < 1 || update.NTP.Port > 65535 {
			return errors.New("ntp.port must be between 1 and 65535")
		}
		if update.NTP.Interval < 1 || update.NTP.Interval > 2147483647 {
			return errors.New("ntp.interval must be between 1 and 2147483647")
		}
	}
	return nil
}

func updateServiceOverrides(svc *config.ServiceConfig, update *serviceOverridesUpdate) error {
	if svc == nil || update == nil {
		return errors.New("nil service override request")
	}
	if err := validateServiceOverrides(update); err != nil {
		return err
	}
	setPtr := func(key string, dst **bool, src *bool) {
		if src == nil {
			return
		}
		v := *src
		*dst = &v
		svc.MarkOverride(key)
	}
	setInt := func(key string, dst **int, src *int) {
		if src == nil {
			return
		}
		v := *src
		*dst = &v
		svc.MarkOverride(key)
	}
	setStr := func(key string, dst **string, src *string) {
		if src == nil {
			return
		}
		v := *src
		*dst = &v
		svc.MarkOverride(key)
	}
	if update.DNS != nil {
		v := *update.DNS
		svc.DNS = &v
		svc.MarkOverride("dns")
	}
	if update.Sniffer != nil {
		v := *update.Sniffer
		svc.Sniffer = &v
		enabled := v.Enable
		svc.SnifferEnabled = &enabled
		svc.MarkOverride("sniffer")
		svc.MarkOverride("sniffer-enabled")
	}
	setPtr("unified-delay", &svc.UnifiedDelay, update.UnifiedDelay)
	setInt("routing-mark", &svc.RoutingMark, update.RoutingMark)
	setPtr("inbound-tfo", &svc.InboundTfo, update.InboundTfo)
	setPtr("inbound-mptcp", &svc.InboundMPTCP, update.InboundMPTCP)
	if update.Authentication != nil {
		v := append([]string(nil), (*update.Authentication)...)
		svc.Authentication = &v
		svc.MarkOverride("authentication")
	}
	setStr("global-ua", &svc.GlobalUA, update.GlobalUA)
	setPtr("etag-support", &svc.ETagSupport, update.ETagSupport)
	setInt("keep-alive-idle", &svc.KeepAliveIdle, update.KeepAliveIdle)
	setInt("keep-alive-interval", &svc.KeepAliveInterval, update.KeepAliveInterval)
	setPtr("disable-keep-alive", &svc.DisableKeepAlive, update.DisableKeepAlive)
	setPtr("geo-auto-update", &svc.GeoAutoUpdate, update.GeoAutoUpdate)
	setInt("geo-update-interval", &svc.GeoUpdateInterval, update.GeoUpdateInterval)
	setPtr("geodata-mode", &svc.GeodataMode, update.GeodataMode)
	setStr("geodata-loader", &svc.GeodataLoader, update.GeodataLoader)
	setStr("geosite-matcher", &svc.GeositeMatcher, update.GeositeMatcher)
	if update.Profile != nil {
		v := *update.Profile
		svc.Profile = &v
		svc.MarkOverride("profile")
	}
	if update.GeoXUrl != nil {
		v := *update.GeoXUrl
		svc.GeoXUrl = &v
		svc.MarkOverride("geox-url")
	}
	if update.Experimental != nil {
		v := *update.Experimental
		svc.Experimental = &v
		svc.MarkOverride("experimental")
	}
	if update.NTP != nil {
		v := *update.NTP
		svc.NTP = &v
		svc.MarkOverride("ntp")
	}
	if update.IPTables != nil {
		v := *update.IPTables
		svc.IPTables = &v
		svc.MarkOverride("iptables")
	}
	if update.Hosts != nil {
		v := make(map[string]any, len(*update.Hosts))
		for k, val := range *update.Hosts {
			v[k] = val
		}
		svc.Hosts = &v
		svc.MarkOverride("hosts")
	}
	if update.Listeners != nil {
		v := make([]map[string]any, len(*update.Listeners))
		for index, item := range *update.Listeners {
			normalized, ok := normalizeJSONNumbers(item).(map[string]any)
			if !ok {
				return fmt.Errorf("listeners[%d] must be an object", index)
			}
			v[index] = normalized
		}
		svc.Listeners = &v
		svc.MarkOverride("listeners")
	}
	if update.Tunnels != nil {
		v := make([]LC.Tunnel, len(*update.Tunnels))
		for index, item := range *update.Tunnels {
			networks := make([]string, 0, len(item.Network))
			for _, network := range item.Network {
				network = strings.ToLower(strings.TrimSpace(network))
				if network != "tcp" && network != "udp" {
					return fmt.Errorf("tunnels[%d]: invalid network %q (use tcp or udp)", index, network)
				}
				networks = append(networks, network)
			}
			if len(networks) == 0 {
				return fmt.Errorf("tunnels[%d]: network is required", index)
			}
			address := strings.TrimSpace(item.Address)
			if _, _, err := net.SplitHostPort(address); err != nil {
				return fmt.Errorf("tunnels[%d]: invalid address %q: %w", index, address, err)
			}
			target := strings.TrimSpace(item.Target)
			if _, _, err := net.SplitHostPort(target); err != nil {
				return fmt.Errorf("tunnels[%d]: invalid target %q: %w", index, target, err)
			}
			v[index] = LC.Tunnel{
				Network: networks,
				Address: address,
				Target:  target,
				Proxy:   strings.TrimSpace(item.Proxy),
			}
		}
		svc.Tunnels = &v
		svc.MarkOverride("tunnels")
	}
	for _, key := range update.Reset {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if !svc.ResetOverride(key) {
			return fmt.Errorf("unknown override key %q", key)
		}
	}
	return nil
}

func patchServiceConfigOverrides(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var update serviceOverridesUpdate
	if err := render.DecodeJSON(r.Body, &update); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "service", "service.overrides.update", "service.yaml", "请求参数无效", err)
		return
	}
	apply := true
	if update.Apply != nil {
		apply = *update.Apply
	}
	if query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("apply"))); query != "" {
		apply = query != "false" && query != "0"
	}
	svc, err := m.CloneService()
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	if err := updateServiceOverrides(svc, &update); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "service", "service.overrides.update", "service.yaml", "更新本地覆盖配置失败", err)
		return
	}
	detail := "更新本地覆盖配置"
	if len(update.Reset) > 0 {
		detail = "重置覆盖项: " + strings.Join(update.Reset, ", ")
	}
	if err := m.UpdateServiceConfigAndApply(r.Context(), svc, apply); err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "apply failed") {
			status = http.StatusBadGateway
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "service", "service.overrides.update", "service.yaml", detail, err)
		return
	}
	recordAudit(r, "service", "service.overrides.update", "service.yaml", detail, nil)
	render.JSON(w, r, render.M{
		"status":  "ok",
		"applied": apply,
	})
}

func serviceUpdateDetail(oldSvc, newSvc *config.ServiceConfig) string {
	if oldSvc == nil || newSvc == nil {
		return "初始化服务配置"
	}
	changed := make([]string, 0)
	add := func(name string, differs bool) {
		if differs {
			changed = append(changed, name)
		}
	}
	add("external-controller", oldSvc.ExternalController != newSvc.ExternalController)
	add("external-controller-routing-mark", oldSvc.ExternalControllerRoutingMark != newSvc.ExternalControllerRoutingMark)
	add("external-controller-pipe", oldSvc.ExternalControllerPipe != newSvc.ExternalControllerPipe)
	add("external-controller-unix", oldSvc.ExternalControllerUnix != newSvc.ExternalControllerUnix)
	add("external-controller-tls", oldSvc.ExternalControllerTLS != newSvc.ExternalControllerTLS)
	add("external-controller-cors", !reflect.DeepEqual(oldSvc.ExternalControllerCors, newSvc.ExternalControllerCors))
	add("external-ui", oldSvc.ExternalUI != newSvc.ExternalUI)
	add("external-ui-url", oldSvc.ExternalUIURL != newSvc.ExternalUIURL)
	add("external-ui-name", oldSvc.ExternalUIName != newSvc.ExternalUIName)
	add("external-doh-server", oldSvc.ExternalDohServer != newSvc.ExternalDohServer)
	add("secret", oldSvc.Secret != newSvc.Secret)
	add("tls", !reflect.DeepEqual(oldSvc.TLS, newSvc.TLS))
	add("proxy-enabled", oldSvc.ProxyEnabled != newSvc.ProxyEnabled)
	if len(changed) == 0 {
		return "无控制面字段变更"
	}
	return "修改字段: " + strings.Join(changed, ", ")
}

// applyServiceSecretChange updates the runtime API authentication secret when
// the control-plane router has authentication middleware installed. When the
// process started without a secret, a restart is required before a new secret
// can take effect (the router was built without auth middleware).
func applyServiceSecretChange(oldSecret, newSecret string) (changed, applied, reauthRequired bool) {
	if oldSecret == newSecret {
		return false, false, false
	}
	changed = true
	reauthRequired = newSecret != ""
	if runtimeSecretHolder.AuthEnabled() {
		setRuntimeSecret(newSecret)
		applied = true
	}
	return changed, applied, reauthRequired
}

func updateServiceConfig(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var update serviceConfigUpdate
	if err := render.DecodeJSON(r.Body, &update); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "service", "service.update", "service.yaml", "请求参数无效", err)
		return
	}
	oldSvc := m.Service()
	oldSecret := ""
	if oldSvc != nil {
		oldSecret = oldSvc.Secret
	}
	svc, err := m.CloneService()
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "service", "service.update", "service.yaml", "克隆服务配置失败", err)
		return
	}
	if update.ExternalController != nil {
		svc.ExternalController = strings.TrimSpace(*update.ExternalController)
	}
	if update.ExternalControllerRoutingMark != nil {
		if *update.ExternalControllerRoutingMark < 0 || *update.ExternalControllerRoutingMark > 4294967295 {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, newError("external-controller-routing-mark must be between 0 and 4294967295"))
			return
		}
		svc.ExternalControllerRoutingMark = *update.ExternalControllerRoutingMark
	}
	if update.ExternalControllerPipe != nil {
		svc.ExternalControllerPipe = strings.TrimSpace(*update.ExternalControllerPipe)
	}
	if update.ExternalControllerUnix != nil {
		svc.ExternalControllerUnix = strings.TrimSpace(*update.ExternalControllerUnix)
	}
	if update.ExternalControllerTLS != nil {
		svc.ExternalControllerTLS = strings.TrimSpace(*update.ExternalControllerTLS)
	}
	if update.ExternalControllerCors != nil {
		svc.ExternalControllerCors = *update.ExternalControllerCors
	}
	if update.ExternalUI != nil {
		svc.ExternalUI = strings.TrimSpace(*update.ExternalUI)
	}
	if update.ExternalUIURL != nil {
		svc.ExternalUIURL = strings.TrimSpace(*update.ExternalUIURL)
	}
	if update.ExternalUIName != nil {
		svc.ExternalUIName = strings.TrimSpace(*update.ExternalUIName)
	}
	if update.ExternalDohServer != nil {
		svc.ExternalDohServer = strings.TrimSpace(*update.ExternalDohServer)
	}
	if update.Secret != nil {
		svc.Secret = *update.Secret
	}
	if update.TLS != nil {
		svc.TLS = *update.TLS
	}
	detail := serviceUpdateDetail(oldSvc, svc)
	apply := !m.IsExplicit()
	if err := m.UpdateServiceConfigAndApply(r.Context(), svc, apply); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "service", "service.update", "service.yaml", detail, err)
		return
	}
	secretChanged, secretApplied, reauthRequired := applyServiceSecretChange(oldSecret, svc.Secret)
	recordAudit(r, "service", "service.update", "service.yaml", detail, nil)
	render.JSON(w, r, render.M{
		"status":           "ok",
		"restart-required": true,
		"secret-changed":   secretChanged,
		"secret-applied":   secretApplied,
		"reauth-required":  reauthRequired,
	})
}

func getConfigSources(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	active := ""
	if svc := m.Service(); svc != nil {
		active = svc.ActiveConfigSource
	}
	render.JSON(w, r, render.M{
		"active":   active,
		"current":  m.CurrentSource(),
		"explicit": m.IsExplicit(),
		"sources":  m.SourcesStatus(),
	})
}

func getSourceName(r *http.Request) string {
	return getEscapeParam(r, "name")
}

func updateConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	if strings.TrimSpace(name) == "" {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("config source name is required"))
		return
	}
	if r.URL.Query().Get("activate") == "true" && m.IsExplicit() {
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, newError(fmt.Sprintf("%v: activate %q", configmanager.ErrExplicitMode, name)))
		recordAudit(r, "config-source", "config-source.activate", name, "CLI 显式配置模式禁止激活配置源", configmanager.ErrExplicitMode)
		return
	}
	var src config.ConfigSource
	if err := render.DecodeJSON(r.Body, &src); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "config-source", "config-source.update", name, "请求参数无效", err)
		return
	}
	src.Name = name
	if err := m.UpdateSource(src); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.update", name, "更新配置源失败", err)
		return
	}
	recordAudit(r, "config-source", "config-source.update", name, "类型: "+src.Type, nil)
	if r.URL.Query().Get("activate") == "true" {
		if err := m.ActivateSource(r.Context(), name); err != nil {
			status := http.StatusBadGateway
			if errors.Is(err, configmanager.ErrExplicitMode) {
				status = http.StatusConflict
			}
			render.Status(r, status)
			render.JSON(w, r, newError(err.Error()))
			recordAudit(r, "config-source", "config-source.activate", name, "保存配置源并激活失败", err)
			return
		}
		recordAudit(r, "config-source", "config-source.activate", name, "保存配置源并激活", nil)
	}
	render.JSON(w, r, render.M{"status": "ok"})
}

func deleteConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	if err := m.DeleteSource(name); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.delete", name, "删除配置源失败", err)
		return
	}
	recordAudit(r, "config-source", "config-source.delete", name, "删除配置源", nil)
	render.NoContent(w, r)
}

func activateConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	if err := m.ActivateSource(r.Context(), name); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, configmanager.ErrExplicitMode) {
			status = http.StatusConflict
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.activate", name, "切换配置源失败", err)
		return
	}
	// Existing connections stay bound to the previous config's outbound nodes;
	// drop them so the newly activated config takes effect immediately.
	closeAllActiveConnections()
	recordAudit(r, "config-source", "config-source.activate", name, "切换为当前生效配置源", nil)
	render.JSON(w, r, render.M{"status": "ok", "active": name})
}

func refreshConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	name := getSourceName(r)
	if m.IsExplicit() {
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, newError(fmt.Sprintf("%v: refresh %q", configmanager.ErrExplicitMode, name)))
		recordAudit(r, "config-source", "config-source.refresh", name, "CLI 显式配置模式禁止刷新配置源", configmanager.ErrExplicitMode)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	active := false
	if svc := m.Service(); svc != nil && svc.ActiveConfigSource == name {
		active = true
		if err := m.BackupBeforeReload(); err != nil {
			render.Status(r, http.StatusInternalServerError)
			render.JSON(w, r, newError(err.Error()))
			recordAudit(r, "config-source", "config-source.refresh", name, "刷新配置源前备份失败", err)
			return
		}
	}
	if err := m.RefreshSource(ctx, name); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, configmanager.ErrExplicitMode) {
			status = http.StatusConflict
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.refresh", name, "刷新配置源失败", err)
		return
	}
	if active {
		// Manual refresh of the active source applies a new config; close old
		// connections so they don't keep using the previous nodes/rules.
		closeAllActiveConnections()
	}
	recordAudit(r, "config-source", "config-source.refresh", name, "刷新配置源", nil)
	render.JSON(w, r, render.M{"status": "ok", "source": name})
}

func getConfigSourceContent(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	info, err := m.ReadSourceContent(getSourceName(r))
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, os.ErrNotExist) || strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, info)
}

func updateConfigSourceContent(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var req struct {
		Content string `json:"content"`
		Apply   *bool  `json:"apply"`
	}
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "config-source", "config-source.content.update", getSourceName(r), "请求参数无效", err)
		return
	}
	apply := true
	if req.Apply != nil {
		apply = *req.Apply
	}
	if query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("apply"))); query != "" {
		apply = query != "false" && query != "0"
	}
	name := getSourceName(r)
	info, applied, err := m.WriteSourceContent(r.Context(), name, req.Content, apply)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.content.update", name, "保存配置源内容失败", err)
		return
	}
	recordAudit(r, "config-source", "config-source.content.update", name, fmt.Sprintf("保存配置内容并%s应用", map[bool]string{true: "", false: "暂不"}[applied]), nil)
	render.JSON(w, r, render.M{
		"status":  "ok",
		"applied": applied,
		"source":  info,
	})
}

func testConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var src config.ConfigSource
	if err := render.DecodeJSON(r.Body, &src); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "config-source", "config-source.test", src.Name, "请求参数无效", err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	result, err := m.TestSource(ctx, src)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.test", src.Name, "测试配置源失败", err)
		return
	}
	recordAudit(r, "config-source", "config-source.test", src.Name, "测试并校验配置源成功", nil)
	render.JSON(w, r, result)
}

func renameConfigSource(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var req struct {
		NewName string `json:"new-name"`
	}
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	oldName := getSourceName(r)
	if err := m.RenameSource(oldName, req.NewName); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config-source", "config-source.rename", oldName, "重命名失败", err)
		return
	}
	recordAudit(r, "config-source", "config-source.rename", oldName, "重命名为: "+strings.TrimSpace(req.NewName), nil)
	render.JSON(w, r, render.M{"status": "ok", "name": strings.TrimSpace(req.NewName)})
}
