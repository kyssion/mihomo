package route

import (
	"context"
	"math"
	"strconv"
	"strings"

	"github.com/metacubex/mihomo/component/profile/cachefile"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/config"
	mihomoDNS "github.com/metacubex/mihomo/dns"
	"github.com/metacubex/mihomo/hub/configmanager"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/miekg/dns"
	"github.com/samber/lo"
)

func dnsRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/query", queryDNS)
	r.Get("/status", getDNSStatus)
	r.Get("/fakeip", listFakeIP)
	return r
}

func currentRawDNS() config.RawDNS {
	var raw *config.RawConfig
	if m := configmanager.Current(); m != nil {
		raw = m.EffectiveRaw()
	}
	if raw == nil {
		return config.DefaultRawConfig().DNS
	}
	return raw.DNS
}

func getDNSStatus(w http.ResponseWriter, r *http.Request) {
	rawDNS := currentRawDNS()
	render.JSON(w, r, render.M{
		"running":                         resolver.Current().DefaultResolver != nil,
		"enable":                          rawDNS.Enable,
		"listen":                          rawDNS.Listen,
		"enhanced-mode":                   rawDNS.EnhancedMode.String(),
		"nameserver":                      rawDNS.NameServer,
		"fallback":                        rawDNS.Fallback,
		"default-nameserver":              rawDNS.DefaultNameserver,
		"nameserver-policy":               rawDNS.NameServerPolicy,
		"proxy-server-nameserver":         rawDNS.ProxyServerNameserver,
		"proxy-server-nameserver-policy":  rawDNS.ProxyServerNameserverPolicy,
		"direct-nameserver":               rawDNS.DirectNameServer,
		"direct-nameserver-follow-policy": rawDNS.DirectNameServerFollowPolicy,
		"fake-ip-range":                   rawDNS.FakeIPRange,
		"fake-ip-range6":                  rawDNS.FakeIPRange6,
		"fake-ip-filter":                  rawDNS.FakeIPFilter,
		"fake-ip-filter-mode":             rawDNS.FakeIPFilterMode,
		"fake-ip-disable-mapping":         rawDNS.FakeIPDisableMapping,
		"fake-ip-enabled":                 resolver.FakeIPEnabled(),
		"fake-ip-ttl":                     rawDNS.FakeIPTTL,
		"cache-algorithm":                 rawDNS.CacheAlgorithm,
		"cache-max-size":                  rawDNS.CacheMaxSize,
		"prefer-h3":                       rawDNS.PreferH3,
		"ipv6":                            rawDNS.IPv6,
		"ipv6-timeout":                    rawDNS.IPv6Timeout,
		"respect-rules":                   rawDNS.RespectRules,
		"use-hosts":                       rawDNS.UseHosts,
		"use-system-hosts":                rawDNS.UseSystemHosts,
		"fallback-filter":                 rawDNS.FallbackFilter,
		"fallback-lazy-query":             rawDNS.FallbackLazyQuery,
		"listen-routing-mark":             rawDNS.ListenRoutingMark,
		"direct-follow-policy":            rawDNS.DirectNameServerFollowPolicy,
	})
}

func listFakeIP(w http.ResponseWriter, r *http.Request) {
	var entries []cachefile.FakeIPEntry
	loadedFromRuntime := false
	if resolver.Current().DefaultHostMapper != nil {
		if runtimeEntries := mihomoDNS.ListFakeIP(); runtimeEntries != nil {
			loadedFromRuntime = true
			for _, entry := range runtimeEntries {
				entries = append(entries, cachefile.FakeIPEntry{
					Host:   entry.Host,
					IP:     entry.IP,
					Family: entry.Family,
				})
			}
		}
	}
	if !loadedFromRuntime {
		cached, err := cachefile.Cache().ListFakeIP()
		if err != nil {
			render.Status(r, http.StatusInternalServerError)
			render.JSON(w, r, newError(err.Error()))
			return
		}
		entries = cached
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	limit := 200
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 1000 {
		limit = 1000
	}
	filtered := make([]cachefile.FakeIPEntry, 0, len(entries))
	for _, entry := range entries {
		if query == "" || strings.Contains(strings.ToLower(entry.Host), query) || strings.Contains(strings.ToLower(entry.IP), query) {
			filtered = append(filtered, entry)
		}
	}
	total := len(filtered)
	if len(filtered) > limit {
		filtered = filtered[:limit]
	}
	render.JSON(w, r, render.M{
		"enabled": resolver.FakeIPEnabled(),
		"total":   total,
		"entries": filtered,
	})
}

func queryDNS(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("name is required"))
		return
	}
	qTypeStr, _ := lo.Coalesce(r.URL.Query().Get("type"), "A")

	qType, exist := dns.StringToType[qTypeStr]
	if !exist {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError("invalid query type"))
		return
	}

	active := resolver.Current().DefaultResolver
	if active == nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError("DNS section is disabled"))
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), resolver.DefaultDNSTimeout)
	defer cancel()

	msg := dns.Msg{}
	msg.SetQuestion(dns.Fqdn(name), qType)
	resp, err := active.ExchangeContext(ctx, &msg)
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		return
	}

	responseData := render.M{
		"Status":   resp.Rcode,
		"Question": resp.Question,
		"TC":       resp.Truncated,
		"RD":       resp.RecursionDesired,
		"RA":       resp.RecursionAvailable,
		"AD":       resp.AuthenticatedData,
		"CD":       resp.CheckingDisabled,
	}

	rr2Json := func(rr dns.RR, _ int) render.M {
		header := rr.Header()
		return render.M{
			"name": header.Name,
			"type": header.Rrtype,
			"TTL":  header.Ttl,
			"data": lo.Substring(rr.String(), len(header.String()), math.MaxUint),
		}
	}

	if len(resp.Answer) > 0 {
		responseData["Answer"] = lo.Map(resp.Answer, rr2Json)
	}
	if len(resp.Ns) > 0 {
		responseData["Authority"] = lo.Map(resp.Ns, rr2Json)
	}
	if len(resp.Extra) > 0 {
		responseData["Additional"] = lo.Map(resp.Extra, rr2Json)
	}

	render.JSON(w, r, responseData)
}
