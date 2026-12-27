package route

import (
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/hub/redact"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

var processStartTime = time.Now()

// ---------- Traffic history ----------

const trafficHistoryMaxSamples = 3600

type trafficSample struct {
	time int64
	up   int64
	down int64
}

var (
	trafficHistoryMu    sync.Mutex
	trafficHistoryRing  [trafficHistoryMaxSamples]trafficSample
	trafficHistoryNext  int
	trafficHistoryCount int
	trafficHistoryOnce  sync.Once
)

func startTrafficHistory() {
	trafficHistoryOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				up, down := statistic.DefaultManager.Now()
				now := time.Now().Unix()
				trafficHistoryMu.Lock()
				trafficHistoryRing[trafficHistoryNext] = trafficSample{time: now, up: up, down: down}
				trafficHistoryNext = (trafficHistoryNext + 1) % trafficHistoryMaxSamples
				if trafficHistoryCount < trafficHistoryMaxSamples {
					trafficHistoryCount++
				}
				trafficHistoryMu.Unlock()
				<-ticker.C
			}
		}()
	})
}

type TrafficHistoryPoint struct {
	Time int64 `json:"time"`
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type TrafficHistoryResponse struct {
	Range         int                   `json:"range"`
	BucketSeconds int                   `json:"bucketSeconds"`
	Points        []TrafficHistoryPoint `json:"points"`
}

func buildTrafficHistory(rangeSeconds int) TrafficHistoryResponse {
	bucketSeconds := (rangeSeconds + 119) / 120
	if bucketSeconds < 1 {
		bucketSeconds = 1
	}
	bucketCount := (rangeSeconds + bucketSeconds - 1) / bucketSeconds
	now := time.Now().Unix()
	nowBucket := now / int64(bucketSeconds)
	firstBucket := nowBucket - int64(bucketCount) + 1

	type bucketAccum struct {
		up, down int64
		count    int64
	}
	sums := make([]bucketAccum, bucketCount)
	trafficHistoryMu.Lock()
	samples := make([]trafficSample, 0, trafficHistoryCount)
	if trafficHistoryCount > 0 {
		start := (trafficHistoryNext - trafficHistoryCount + trafficHistoryMaxSamples) % trafficHistoryMaxSamples
		for i := 0; i < trafficHistoryCount; i++ {
			samples = append(samples, trafficHistoryRing[(start+i)%trafficHistoryMaxSamples])
		}
	}
	trafficHistoryMu.Unlock()
	for _, sample := range samples {
		if sample.time < now-int64(rangeSeconds) || sample.time > now+1 {
			continue
		}
		bucket := sample.time/int64(bucketSeconds) - firstBucket
		if bucket < 0 || bucket >= int64(len(sums)) {
			continue
		}
		sums[bucket].up += sample.up
		sums[bucket].down += sample.down
		sums[bucket].count++
	}
	points := make([]TrafficHistoryPoint, bucketCount)
	for i := range sums {
		pointTime := (firstBucket + int64(i) + 1) * int64(bucketSeconds) * 1000
		if sums[i].count > 0 {
			points[i] = TrafficHistoryPoint{
				Time: pointTime,
				Up:   sums[i].up / sums[i].count,
				Down: sums[i].down / sums[i].count,
			}
		} else {
			points[i] = TrafficHistoryPoint{Time: pointTime}
		}
	}
	return TrafficHistoryResponse{
		Range:         rangeSeconds,
		BucketSeconds: bucketSeconds,
		Points:        points,
	}
}

func getTrafficHistory(w http.ResponseWriter, r *http.Request) {
	startTrafficHistory()
	rangeSeconds := 60
	if rangeStr := r.URL.Query().Get("range"); rangeStr != "" {
		parsed, err := strconv.Atoi(rangeStr)
		if err != nil || parsed <= 0 || parsed > trafficHistoryMaxSamples {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, newError("range must be between 1 and 3600 seconds"))
			return
		}
		rangeSeconds = parsed
	}
	render.JSON(w, r, buildTrafficHistory(rangeSeconds))
}

// ---------- Config summary ----------

type ConfigSummary struct {
	ProxyCount          int    `json:"proxyCount"`
	ProxyGroupCount     int    `json:"proxyGroupCount"`
	RuleCount           int    `json:"ruleCount"`
	SubRuleCount        int    `json:"subRuleCount"`
	SubRuleGroupCount   int    `json:"subRuleGroupCount"`
	ProxyProviderCount  int    `json:"proxyProviderCount"`
	RuleProviderCount   int    `json:"ruleProviderCount"`
	ProviderCount       int    `json:"providerCount"`
	ListenerCount       int    `json:"listenerCount"`
	DisabledRuleCount   int    `json:"disabledRuleCount"`
	ConfigSourceCount   int    `json:"configSourceCount"`
	ActiveConfigSource  string `json:"activeConfigSource,omitempty"`
	CurrentConfigSource string `json:"currentConfigSource,omitempty"`
	ProxyPaused         bool   `json:"proxyPaused"`
	SecretSet           bool   `json:"secretSet"`
	ControlExposed      bool   `json:"controlExposed"`
	GeoAutoUpdate       bool   `json:"geoAutoUpdate"`
	GeoUpdateInterval   int    `json:"geoUpdateInterval"`
	ExternalUI          string `json:"externalUI,omitempty"`
	ExternalUIURL       string `json:"externalUIURL,omitempty"`
	Explicit            bool   `json:"explicit"`
}

func isBuiltinProxyName(name string) bool {
	switch name {
	case "DIRECT", "REJECT", "REJECT-DROP", "COMPATIBLE", "PASS", "PASS-RULE":
		return true
	default:
		return false
	}
}

func buildConfigSummary() ConfigSummary {
	summary := ConfigSummary{ProxyPaused: executor.ProxyPaused()}
	proxies := tunnel.Proxies()
	for name, proxy := range proxies {
		if _, ok := proxy.Adapter().(outboundgroup.ProxyGroup); ok {
			summary.ProxyGroupCount++
		} else if !isBuiltinProxyName(name) {
			summary.ProxyCount++
		}
	}
	rules := tunnel.Rules()
	summary.RuleCount = len(rules)
	for _, rule := range rules {
		if ruleWrapper, ok := rule.(C.RuleWrapper); ok && ruleWrapper.IsDisabled() {
			summary.DisabledRuleCount++
		}
	}
	summary.SubRuleCount = len(tunnel.SubRules())
	summary.SubRuleGroupCount = summary.SubRuleCount // legacy subRuleCount is kept as the group count alias
	for _, provider := range tunnel.Providers() {
		if provider.VehicleType() != P.Compatible {
			summary.ProxyProviderCount++
		}
	}
	summary.RuleProviderCount = len(tunnel.RuleProviders())
	summary.ProviderCount = summary.ProxyProviderCount + summary.RuleProviderCount
	summary.ListenerCount = len(tunnel.Listeners())
	if m := configmanager.Current(); m != nil {
		if svc := m.Service(); svc != nil {
			summary.ConfigSourceCount = len(svc.ConfigSources)
			summary.ActiveConfigSource = svc.ActiveConfigSource
			summary.ExternalUI = svc.ExternalUI
			summary.ExternalUIURL = redact.URL(svc.ExternalUIURL)
		}
		summary.CurrentConfigSource = m.CurrentSource()
		summary.Explicit = m.IsExplicit()
		if raw := m.EffectiveRaw(); raw != nil {
			summary.SecretSet = raw.Secret != ""
			exposed, _ := controlEndpointExposure(raw.ExternalController)
			tlsExposed, _ := controlEndpointExposure(raw.ExternalControllerTLS)
			summary.ControlExposed = exposed || tlsExposed
			summary.GeoAutoUpdate = raw.GeoAutoUpdate
			summary.GeoUpdateInterval = raw.GeoUpdateInterval
		} else if svc := m.Service(); svc != nil {
			summary.SecretSet = svc.Secret != ""
			summary.GeoAutoUpdate = svc.GeoAutoUpdate != nil && *svc.GeoAutoUpdate
			if svc.GeoUpdateInterval != nil {
				summary.GeoUpdateInterval = *svc.GeoUpdateInterval
			}
		}
	}
	return summary
}

func getConfigSummary(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, buildConfigSummary())
}

// ---------- Health diagnostics ----------

type PortStatus struct {
	Name      string `json:"name"`
	Desired   int    `json:"desired"`
	Actual    int    `json:"actual"`
	Listening bool   `json:"listening"`
	Address   string `json:"address,omitempty"`
	Note      string `json:"note,omitempty"`
}

type GeoFileStatus struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	Exists bool   `json:"exists"`
	Size   int64  `json:"size"`
}

type NetworkDiagnostics struct {
	ProxyPaused bool         `json:"proxyPaused"`
	Ports       []PortStatus `json:"ports"`
	TunDesired  bool         `json:"tunDesired"`
	TunEnabled  bool         `json:"tunEnabled"`
	TunStack    string       `json:"tunStack"`
	TunDevice   string       `json:"tunDevice,omitempty"`
	DNSRunning  bool         `json:"dnsRunning"`
	DNSListen   string       `json:"dnsListen,omitempty"`
}

type HealthWarning struct {
	Severity string     `json:"severity"`
	Category string     `json:"category"`
	Title    string     `json:"title"`
	Message  string     `json:"message"`
	Target   string     `json:"target,omitempty"`
	Action   string     `json:"action,omitempty"`
	Time     *time.Time `json:"time,omitempty"`
}

type RuleCheckDiagnostics struct {
	Total            int      `json:"total"`
	SubRuleGroups    int      `json:"subRuleGroups"`
	SubRuleCount     int      `json:"subRuleCount"`
	MissingProviders []string `json:"missingProviders"`
	MissingTargets   []string `json:"missingTargets"`
}

type SecurityCheck struct {
	Name             string `json:"name"`
	Address          string `json:"address"`
	Enabled          bool   `json:"enabled"`
	Exposed          bool   `json:"exposed"`
	Loopback         bool   `json:"loopback"`
	SecretSet        bool   `json:"secretSet"`
	SecretApplicable bool   `json:"secretApplicable"`
	Risk             string `json:"risk,omitempty"`
	Message          string `json:"message,omitempty"`
}

type SecurityDiagnostics struct {
	SecretSet       bool            `json:"secretSet"`
	Exposed         bool            `json:"exposed"`
	RiskLevel       string          `json:"riskLevel"`
	Checks          []SecurityCheck `json:"checks"`
	Recommendations []string        `json:"recommendations,omitempty"`
}

func controlEndpointExposure(address string) (exposed bool, loopback bool) {
	address = strings.TrimSpace(address)
	if address == "" {
		return false, false
	}
	address = strings.TrimPrefix(strings.TrimPrefix(address, "http://"), "https://")
	host := address
	if parsedHost, _, err := net.SplitHostPort(address); err == nil {
		host = parsedHost
	} else if strings.HasPrefix(address, "[") && strings.HasSuffix(address, "]") {
		host = strings.TrimPrefix(strings.TrimSuffix(address, "]"), "[")
	}
	host = strings.TrimSpace(strings.Trim(host, "[]"))
	switch strings.ToLower(host) {
	case "", "*", "0.0.0.0", "::":
		return true, false
	case "localhost":
		return false, true
	}
	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() {
			return false, true
		}
		return true, false
	}
	// Hostnames other than localhost may resolve to non-loopback addresses.
	return true, false
}

type HealthReport struct {
	Status    string               `json:"status"`
	CheckedAt time.Time            `json:"checkedAt"`
	Warnings  []HealthWarning      `json:"warnings"`
	Summary   ConfigSummary        `json:"summary"`
	Network   NetworkDiagnostics   `json:"network"`
	GeoFiles  []GeoFileStatus      `json:"geoFiles"`
	RuleCheck RuleCheckDiagnostics `json:"ruleChecks"`
	Security  SecurityDiagnostics  `json:"security"`
}

func portBindAddress(raw *config.RawConfig) string {
	if raw == nil {
		return ""
	}
	bind := strings.TrimSpace(raw.BindAddress)
	if bind == "*" || bind == "" {
		if raw.AllowLan {
			bind = "0.0.0.0"
		} else {
			bind = "127.0.0.1"
		}
	}
	return bind
}

func portAddress(bind string, port int) string {
	if bind == "" || port <= 0 {
		return ""
	}
	return net.JoinHostPort(bind, strconv.Itoa(port))
}

func buildHealthReport() HealthReport {
	now := time.Now()
	report := HealthReport{
		Status:    "ok",
		CheckedAt: now,
		Warnings:  make([]HealthWarning, 0),
		Summary:   buildConfigSummary(),
	}
	addWarning := func(severity, category, title, message, target, action string, at *time.Time) {
		report.Warnings = append(report.Warnings, HealthWarning{
			Severity: severity,
			Category: category,
			Title:    title,
			Message:  message,
			Target:   target,
			Action:   action,
			Time:     at,
		})
	}

	// Config sources
	manager := configmanager.Current()
	if manager != nil {
		for _, src := range manager.SourcesStatus() {
			if src.LastError != "" {
				severity := "warning"
				if src.Active {
					severity = "error"
				}
				addWarning(severity, "config-source", "配置源拉取失败", src.LastError, src.Name, "#/sources", src.LastErrorAt)
			}
			if src.Active && src.FromCache {
				addWarning("warning", "config-source", "当前配置源使用缓存快照", "远程配置源拉取失败，正在使用本地缓存快照运行", src.Name, "#/sources", nil)
			}
		}
	}

	// Providers (sorted for deterministic reports)
	proxyProviders := tunnel.Providers()
	proxyProviderNames := make([]string, 0, len(proxyProviders))
	for name := range proxyProviders {
		proxyProviderNames = append(proxyProviderNames, name)
	}
	sort.Strings(proxyProviderNames)
	for _, name := range proxyProviderNames {
		provider := proxyProviders[name]
		if statusProvider, ok := provider.(P.StatusProvider); ok {
			status := statusProvider.Status()
			if status.LastError != "" {
				addWarning("error", "provider", "代理 Provider 更新失败", status.LastError, name, "#/providers?tab=proxy", status.LastErrorAt)
			}
		}
	}
	ruleProviders := tunnel.RuleProviders()
	ruleProviderNames := make([]string, 0, len(ruleProviders))
	for name := range ruleProviders {
		ruleProviderNames = append(ruleProviderNames, name)
	}
	sort.Strings(ruleProviderNames)
	for _, name := range ruleProviderNames {
		provider := ruleProviders[name]
		if statusProvider, ok := provider.(P.StatusProvider); ok {
			status := statusProvider.Status()
			if status.LastError != "" {
				addWarning("error", "provider", "规则 Provider 更新失败", status.LastError, name, "#/providers?tab=rule", status.LastErrorAt)
			}
		}
	}

	raw := (*config.RawConfig)(nil)
	if manager != nil {
		raw = manager.EffectiveRaw()
	}
	if raw == nil {
		raw = config.DefaultRawConfig()
	}

	// Network / listeners / TUN / DNS diagnostics
	paused := executor.ProxyPaused()
	tunState := listener.GetTunConf()
	ports := listener.GetPorts()
	bind := portBindAddress(raw)
	portSpecs := []struct {
		name    string
		desired int
		actual  int
		link    string
	}{
		{"Mixed 端口", raw.MixedPort, ports.MixedPort, "mixed-port"},
		{"HTTP 端口", raw.Port, ports.Port, "port"},
		{"SOCKS 端口", raw.SocksPort, ports.SocksPort, "socks-port"},
		{"Redir 端口", raw.RedirPort, ports.RedirPort, "redir-port"},
		{"TProxy 端口", raw.TProxyPort, ports.TProxyPort, "tproxy-port"},
	}
	network := NetworkDiagnostics{ProxyPaused: paused}
	network.DNSListen = raw.DNS.Listen
	network.DNSRunning = resolver.DefaultResolver != nil
	network.TunDesired = raw.Tun.Enable
	network.TunEnabled = !paused && tunState.Enable
	network.TunStack = raw.Tun.Stack.String()
	network.TunDevice = raw.Tun.Device
	if tunState.Enable && tunState.Device != "" {
		network.TunDevice = tunState.Device
	}
	for _, spec := range portSpecs {
		actual := spec.actual
		status := PortStatus{
			Name:      spec.name,
			Desired:   spec.desired,
			Actual:    actual,
			Listening: actual > 0,
			Address:   portAddress(bind, spec.desired),
		}
		if paused {
			status.Note = "代理已暂停"
		} else if spec.desired > 0 && actual == 0 {
			status.Note = "未能监听，可能端口被占用或权限不足"
			addWarning("warning", "listener", spec.name+"未监听",
				"配置端口 "+strconv.Itoa(spec.desired)+" 未成功监听，可能被占用或无权限（可用 lsof -i :"+strconv.Itoa(spec.desired)+" 或 ss -ltnp 检查）",
				spec.name, "#/diagnostics", nil)
		}
		network.Ports = append(network.Ports, status)
	}
	if !paused && raw.Tun.Enable && !network.TunEnabled {
		addWarning("error", "tun", "TUN 未成功启用", "TUN 已配置启用但运行状态为关闭，可能缺少管理员/root 权限或虚拟网卡不可用", "tun", "#/diagnostics", nil)
	}

	// Geo files
	geoChecks := []struct {
		name string
		path string
	}{
		{"GeoIP.dat", C.Path.GeoIP()},
		{"GeoSite.dat", C.Path.GeoSite()},
		{"MMDB", C.Path.MMDB()},
		{"ASN.mmdb", C.Path.ASN()},
	}
	for _, check := range geoChecks {
		status := GeoFileStatus{Name: check.name, Path: check.path}
		if check.path != "" {
			if stat, err := os.Stat(check.path); err == nil {
				status.Exists = true
				status.Size = stat.Size()
			}
		}
		report.GeoFiles = append(report.GeoFiles, status)
	}
	usesGeoIP, usesGeoSite := false, false
	markGeoUsage := func(rule C.Rule) {
		switch rule.RuleType() {
		case C.GEOIP, C.SrcGEOIP:
			usesGeoIP = true
		case C.GEOSITE:
			usesGeoSite = true
		}
	}
	for _, rule := range tunnel.Rules() {
		markGeoUsage(rule)
	}
	for _, group := range tunnel.SubRules() {
		for _, rule := range group {
			markGeoUsage(rule)
		}
	}
	if raw.DNS.Enable && raw.DNS.FallbackFilter.GeoIP {
		usesGeoIP = true
	}
	if len(raw.DNS.FallbackFilter.GeoSite) > 0 {
		usesGeoSite = true
	}
	if usesGeoIP {
		path := C.Path.MMDB()
		if raw.GeodataMode {
			path = C.Path.GeoIP()
		}
		if path == "" {
			addWarning("warning", "geo", "GeoIP 数据库缺失", "配置使用了 GeoIP，但未找到 GeoIP 数据库文件", path, "#/settings", nil)
		} else if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			addWarning("warning", "geo", "GeoIP 数据库缺失", "配置使用了 GeoIP，但数据库文件不存在："+path, path, "#/settings", nil)
		}
	}
	if usesGeoSite {
		path := C.Path.GeoSite()
		if path == "" {
			addWarning("warning", "geo", "GeoSite 数据库缺失", "配置使用了 GeoSite，但未找到 GeoSite.dat", path, "#/settings", nil)
		} else if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			addWarning("warning", "geo", "GeoSite 数据库缺失", "配置使用了 GeoSite，但数据库文件不存在："+path, path, "#/settings", nil)
		}
	}

	// Rule references
	ruleCheck := RuleCheckDiagnostics{SubRuleGroups: len(tunnel.SubRules())}
	proxies := tunnel.Proxies()
	ruleProviders = tunnel.RuleProviders()
	missingProviderSet := map[string]struct{}{}
	missingTargetSet := map[string]struct{}{}
	checkRule := func(rule C.Rule) {
		ruleCheck.Total++
		for _, providerName := range rule.ProviderNames() {
			if _, ok := ruleProviders[providerName]; !ok {
				missingProviderSet[providerName] = struct{}{}
			}
		}
		if rule.RuleType() == C.SubRules {
			return
		}
		if target := rule.Adapter(); target != "" {
			if _, ok := proxies[target]; !ok {
				missingTargetSet[target] = struct{}{}
			}
		}
	}
	for _, rule := range tunnel.Rules() {
		checkRule(rule)
	}
	for _, subRules := range tunnel.SubRules() {
		for _, rule := range subRules {
			ruleCheck.SubRuleCount++
			checkRule(rule)
		}
	}
	for name := range missingProviderSet {
		ruleCheck.MissingProviders = append(ruleCheck.MissingProviders, name)
	}
	for name := range missingTargetSet {
		ruleCheck.MissingTargets = append(ruleCheck.MissingTargets, name)
	}
	sort.Strings(ruleCheck.MissingProviders)
	sort.Strings(ruleCheck.MissingTargets)
	if len(ruleCheck.MissingProviders) > 0 {
		addWarning("error", "rule", "规则引用的 Provider 缺失",
			"以下规则 Provider 未被加载："+strings.Join(ruleCheck.MissingProviders, ", "),
			strings.Join(ruleCheck.MissingProviders, ","), "#/providers?tab=rule", nil)
	}
	if len(ruleCheck.MissingTargets) > 0 {
		addWarning("error", "rule", "规则目标代理缺失",
			"以下规则目标不在当前代理列表中："+strings.Join(ruleCheck.MissingTargets, ", "),
			strings.Join(ruleCheck.MissingTargets, ","), "#/rules", nil)
	}
	report.RuleCheck = ruleCheck
	if raw.DNS.Enable && resolver.DefaultResolver == nil && !paused {
		addWarning("warning", "dns", "DNS 解析器未初始化",
			"DNS 已在配置中启用，但当前解析器未就绪，请检查 DNS 配置或查看日志", "dns", "#/dns", nil)
	}

	// Security diagnostics: control plane exposure and API authentication.
	controlAddr := raw.ExternalController
	controlTLSAddr := raw.ExternalControllerTLS
	controlUnix := raw.ExternalControllerUnix
	controlPipe := raw.ExternalControllerPipe
	secret := raw.Secret
	if manager != nil {
		if svc := manager.Service(); svc != nil {
			controlAddr = svc.ExternalController
			controlTLSAddr = svc.ExternalControllerTLS
			controlUnix = svc.ExternalControllerUnix
			controlPipe = svc.ExternalControllerPipe
			secret = svc.Secret
		}
	}
	if runtimeAddr, runtimeTLS, runtimeUnix, runtimePipe, recorded := currentRuntimeController(); recorded {
		controlAddr = runtimeAddr
		controlTLSAddr = runtimeTLS
		controlUnix = runtimeUnix
		controlPipe = runtimePipe
		if runtimeSecretHolder.AuthEnabled() {
			secret = runtimeSecretHolder.Get()
		} else {
			secret = ""
		}
	}
	security := SecurityDiagnostics{
		SecretSet:       secret != "",
		RiskLevel:       "ok",
		Checks:          make([]SecurityCheck, 0),
		Recommendations: make([]string, 0),
	}
	networkControlConfigured := false
	appendControlCheck := func(name, address string) {
		address = strings.TrimSpace(address)
		if address == "" {
			return
		}
		networkControlConfigured = true
		exposed, loopback := controlEndpointExposure(address)
		check := SecurityCheck{
			Name:             name,
			Address:          address,
			Enabled:          true,
			Exposed:          exposed,
			Loopback:         loopback,
			SecretSet:        security.SecretSet,
			SecretApplicable: true,
		}
		if exposed {
			security.Exposed = true
			if !security.SecretSet {
				check.Risk = "error"
				check.Message = "监听非回环地址且未设置 API 密钥"
				if security.RiskLevel != "error" {
					security.RiskLevel = "error"
				}
				addWarning("error", "security", "控制面监听地址对外暴露且未设置 API 密钥",
					fmt.Sprintf("控制面 %s 监听在 %s，可被局域网或公网访问且 secret 为空，请改为仅监听 127.0.0.1 或设置强 API 密钥", name, address),
					name, "#/sources", nil)
			} else {
				check.Risk = "warning"
				check.Message = "监听非回环地址，请确认防火墙与强 API 密钥"
				if security.RiskLevel == "ok" {
					security.RiskLevel = "warning"
				}
				addWarning("warning", "security", "控制面监听地址对外暴露",
					fmt.Sprintf("控制面 %s 监听在 %s（非回环地址），请确保防火墙已限制访问并配置强 API 密钥，或改为仅监听 127.0.0.1", name, address),
					name, "#/sources", nil)
			}
		} else {
			check.Message = "仅本机回环地址可访问"
		}
		security.Checks = append(security.Checks, check)
	}
	appendControlCheck("HTTP 控制面", controlAddr)
	appendControlCheck("TLS 控制面", controlTLSAddr)
	if strings.TrimSpace(controlUnix) != "" {
		security.Checks = append(security.Checks, SecurityCheck{
			Name:             "Unix Socket",
			Address:          controlUnix,
			Enabled:          true,
			Loopback:         true,
			SecretSet:        security.SecretSet,
			SecretApplicable: false,
			Message:          "仅本机 Unix Socket 可访问",
		})
	}
	if strings.TrimSpace(controlPipe) != "" {
		security.Checks = append(security.Checks, SecurityCheck{
			Name:             "Named Pipe",
			Address:          controlPipe,
			Enabled:          true,
			Loopback:         true,
			SecretSet:        security.SecretSet,
			SecretApplicable: false,
			Message:          "仅本机命名管道可访问",
		})
	}
	if security.Exposed {
		security.Recommendations = append(security.Recommendations, "将 external-controller / external-controller-tls 限制为 127.0.0.1 或 [::1]，仅在本机管理")
	}
	if !security.SecretSet && networkControlConfigured {
		security.Recommendations = append(security.Recommendations, "设置强 API 密钥（secret），保护控制面 API 不被未授权访问")
	}
	if len(security.Recommendations) == 0 && len(security.Checks) > 0 {
		if networkControlConfigured {
			security.Recommendations = append(security.Recommendations, "当前控制面仅监听本机回环地址且 API 密钥已设置，安全配置良好")
		} else {
			security.Recommendations = append(security.Recommendations, "当前控制面仅通过本机 Unix Socket / Named Pipe 访问，配置安全")
		}
	}
	report.Security = security

	report.Network = network
	for _, warning := range report.Warnings {
		if warning.Severity == "error" {
			report.Status = "error"
			break
		}
		if warning.Severity == "warning" {
			report.Status = "warning"
		}
	}
	return report
}

func getConfigHealth(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, buildHealthReport())
}

// ---------- Top stats ----------

type TopStat struct {
	Name        string `json:"name"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
	Total       int64  `json:"total"`
	Connections int    `json:"connections"`
}

type TopRuleStat struct {
	Index   int    `json:"index"`
	Rule    string `json:"rule"`
	Type    string `json:"type"`
	Payload string `json:"payload,omitempty"`
	Target  string `json:"target"`
	Hits    uint64 `json:"hits"`
	Misses  uint64 `json:"misses"`
}

type TopStats struct {
	TopDomains []TopStat     `json:"topDomains"`
	TopProxies []TopStat     `json:"topProxies"`
	TopRules   []TopRuleStat `json:"topRules"`
	UpdatedAt  time.Time     `json:"updatedAt"`
}

type connBytes struct {
	up   int64
	down int64
}

type topStatsAttribution struct {
	domain string
	proxy  string
}

type topStatsAccumulator struct {
	mu      sync.Mutex
	domains map[string]*TopStat
	proxies map[string]*TopStat
	prev    map[string]connBytes
	counted map[string]topStatsAttribution
}

type topStatsConnection struct {
	bytes connBytes
	meta  *C.Metadata
	chain C.Chain
}

var (
	topStatsAcc = &topStatsAccumulator{
		domains: map[string]*TopStat{},
		proxies: map[string]*TopStat{},
		prev:    map[string]connBytes{},
		counted: map[string]topStatsAttribution{},
	}
	topStatsOnce sync.Once
)

func startTopStatsAggregator() {
	topStatsOnce.Do(func() {
		topStatsAcc.scan()
		go func() {
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for range ticker.C {
				topStatsAcc.scan()
			}
		}()
	})
}

func connectionChainDisplay(chain C.Chain) string {
	parts := make([]string, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		if chain[i] != "" {
			parts = append(parts, chain[i])
		}
	}
	if len(parts) == 0 {
		return "DIRECT"
	}
	return strings.Join(parts, " → ")
}

const (
	maxTopStatsEntries         = 4096
	maxRecentClosedForTopStats = 200
)

func (a *topStatsAccumulator) scan() {
	current := map[string]topStatsConnection{}
	statistic.DefaultManager.Range(func(tracker statistic.Tracker) bool {
		info := tracker.Info()
		if info == nil {
			return true
		}
		current[tracker.ID()] = topStatsConnection{
			bytes: connBytes{up: info.UploadTotal.Load(), down: info.DownloadTotal.Load()},
			meta:  info.Metadata,
			chain: info.Chain,
		}
		return true
	})
	// Connections closed since the previous scan have final byte counters in
	// the recent closed history. Fold that tail delta in before dropping them.
	a.mu.Lock()
	prevIDs := make(map[string]struct{}, len(a.prev))
	for id := range a.prev {
		prevIDs[id] = struct{}{}
	}
	a.mu.Unlock()
	for _, closed := range statistic.DefaultManager.RecentlyClosed(maxRecentClosedForTopStats) {
		id := closed.UUID.String()
		if _, active := current[id]; active {
			continue
		}
		if _, tracked := prevIDs[id]; !tracked {
			continue
		}
		if _, done := current[id]; done {
			continue
		}
		meta := closed.Metadata
		current[id] = topStatsConnection{
			bytes: connBytes{up: closed.Upload, down: closed.Download},
			meta:  &meta,
			chain: closed.Chain,
		}
	}
	a.aggregate(current)
}

func (a *topStatsAccumulator) aggregate(current map[string]topStatsConnection) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.domains == nil {
		a.domains = map[string]*TopStat{}
	}
	if a.proxies == nil {
		a.proxies = map[string]*TopStat{}
	}
	if a.counted == nil {
		a.counted = map[string]topStatsAttribution{}
	}
	nextCounted := make(map[string]topStatsAttribution, len(a.counted))
	for id, conn := range current {
		prev, existed := a.prev[id]
		delta := connBytes{}
		if !existed {
			delta = conn.bytes
		} else {
			delta.up = conn.bytes.up - prev.up
			delta.down = conn.bytes.down - prev.down
			if delta.up < 0 {
				delta.up = 0
			}
			if delta.down < 0 {
				delta.down = 0
			}
		}
		attribution := a.counted[id]
		if delta.up == 0 && delta.down == 0 {
			if attribution.domain != "" || attribution.proxy != "" {
				nextCounted[id] = attribution
			}
			continue
		}
		meta := conn.meta
		domain := ""
		if meta != nil {
			domain = meta.Host
			if domain == "" {
				domain = meta.SniffHost
			}
			if domain == "" && meta.DstIP.IsValid() {
				domain = meta.DstIP.String()
			}
		}
		if domain != "" {
			entry := a.domains[domain]
			if entry == nil {
				entry = &TopStat{Name: domain}
				a.domains[domain] = entry
			}
			if attribution.domain != domain {
				entry.Connections++
				attribution.domain = domain
			}
			entry.Upload += delta.up
			entry.Download += delta.down
			entry.Total = entry.Upload + entry.Download
		}
		proxyChain := connectionChainDisplay(conn.chain)
		entry := a.proxies[proxyChain]
		if entry == nil {
			entry = &TopStat{Name: proxyChain}
			a.proxies[proxyChain] = entry
		}
		if attribution.proxy != proxyChain {
			entry.Connections++
			attribution.proxy = proxyChain
		}
		entry.Upload += delta.up
		entry.Download += delta.down
		entry.Total = entry.Upload + entry.Download
		nextCounted[id] = attribution
	}
	a.counted = nextCounted
	a.prev = make(map[string]connBytes, len(current))
	for id, conn := range current {
		a.prev[id] = conn.bytes
	}
	pruneTopStatsMap(a.domains, maxTopStatsEntries)
	pruneTopStatsMap(a.proxies, maxTopStatsEntries)
}

func pruneTopStatsMap(stats map[string]*TopStat, max int) {
	if len(stats) <= max {
		return
	}
	entries := make([]*TopStat, 0, len(stats))
	for _, entry := range stats {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Total == entries[j].Total {
			return entries[i].Name < entries[j].Name
		}
		return entries[i].Total < entries[j].Total
	})
	for _, entry := range entries[:len(entries)-max] {
		delete(stats, entry.Name)
	}
}

func topStatsFromMap(stats map[string]*TopStat, limit int) []TopStat {
	list := make([]TopStat, 0, len(stats))
	for _, stat := range stats {
		list = append(list, *stat)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Total == list[j].Total {
			return list[i].Name < list[j].Name
		}
		return list[i].Total > list[j].Total
	})
	if len(list) > limit {
		list = list[:limit]
	}
	return list
}

func buildTopStats(limit int) TopStats {
	startTopStatsAggregator()
	topStatsAcc.mu.Lock()
	domains := topStatsFromMap(topStatsAcc.domains, limit)
	proxies := topStatsFromMap(topStatsAcc.proxies, limit)
	topStatsAcc.mu.Unlock()

	rules := make([]TopRuleStat, 0, len(tunnel.Rules()))
	for index, rule := range tunnel.Rules() {
		name := rule.RuleType().String()
		if payload := rule.Payload(); payload != "" {
			name += "(" + payload + ")"
		}
		stat := TopRuleStat{
			Index:   index,
			Rule:    name,
			Type:    rule.RuleType().String(),
			Payload: rule.Payload(),
			Target:  rule.Adapter(),
		}
		if ruleWrapper, ok := rule.(C.RuleWrapper); ok {
			stat.Hits = ruleWrapper.HitCount()
			stat.Misses = ruleWrapper.MissCount()
		}
		rules = append(rules, stat)
	}
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Hits == rules[j].Hits {
			return rules[i].Index < rules[j].Index
		}
		return rules[i].Hits > rules[j].Hits
	})
	visible := make([]TopRuleStat, 0, limit)
	for _, rule := range rules {
		if rule.Hits == 0 || len(visible) >= limit {
			break
		}
		visible = append(visible, rule)
	}
	return TopStats{TopDomains: domains, TopProxies: proxies, TopRules: visible, UpdatedAt: time.Now()}
}

func getTopStats(w http.ResponseWriter, r *http.Request) {
	limit := 5
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 20 {
		limit = 20
	}
	render.JSON(w, r, buildTopStats(limit))
}

func startOverviewBackgroundTasks() {
	startTrafficHistory()
	startTopStatsAggregator()
}
