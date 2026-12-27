package route

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"

	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/hub/audit"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/redact"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
)

func diagnosticsRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/export", exportDiagnostics)
	return r
}

type diagnosticsServiceInfo struct {
	ProxyEnabled           bool              `json:"proxyEnabled"`
	ActiveConfigSource     string            `json:"activeConfigSource"`
	CurrentConfigSource    string            `json:"currentConfigSource,omitempty"`
	Explicit               bool              `json:"explicit"`
	HomeDir                string            `json:"homeDir,omitempty"`
	ServicePath            string            `json:"servicePath,omitempty"`
	ExternalController     string            `json:"externalController,omitempty"`
	ExternalControllerTLS  string            `json:"externalControllerTLS,omitempty"`
	ExternalControllerUnix string            `json:"externalControllerUnix,omitempty"`
	ExternalControllerPipe string            `json:"externalControllerPipe,omitempty"`
	ExternalUI             string            `json:"externalUI,omitempty"`
	ExternalUIURL          string            `json:"externalUIURL,omitempty"`
	SecretSet              bool              `json:"secretSet"`
	GeoAutoUpdate          bool              `json:"geoAutoUpdate"`
	GeoUpdateInterval      int               `json:"geoUpdateInterval"`
	GeoMode                bool              `json:"geodataMode"`
	GeoXURL                map[string]string `json:"geoxURL,omitempty"`
}

type diagnosticsSourceError struct {
	Time  time.Time `json:"time"`
	Error string    `json:"error"`
}

type diagnosticsSourceInfo struct {
	Name           string                   `json:"name"`
	Type           string                   `json:"type"`
	Path           string                   `json:"path,omitempty"`
	URL            string                   `json:"url,omitempty"`
	Active         bool                     `json:"active"`
	FromCache      bool                     `json:"fromCache"`
	Interval       int                      `json:"interval,omitempty"`
	Timeout        int                      `json:"timeout,omitempty"`
	Size           int                      `json:"size,omitempty"`
	SHA256         string                   `json:"sha256,omitempty"`
	LastError      string                   `json:"lastError,omitempty"`
	LastErrorAt    *time.Time               `json:"lastErrorAt,omitempty"`
	LastSuccessAt  *time.Time               `json:"lastSuccessAt,omitempty"`
	NextRefreshAt  *time.Time               `json:"nextRefreshAt,omitempty"`
	ErrorHistory   []diagnosticsSourceError `json:"errorHistory,omitempty"`
	HeaderRedacted bool                     `json:"headerRedacted,omitempty"`
}

type diagnosticsProviderInfo struct {
	Name          string               `json:"name"`
	Kind          string               `json:"kind"`
	Type          string               `json:"type"`
	VehicleType   string               `json:"vehicleType"`
	Count         int                  `json:"count"`
	TestURL       string               `json:"testURL,omitempty"`
	HealthCheck   *P.HealthCheckStatus `json:"healthCheck,omitempty"`
	LastError     string               `json:"lastError,omitempty"`
	LastErrorAt   *time.Time           `json:"lastErrorAt,omitempty"`
	LastSuccessAt *time.Time           `json:"lastSuccessAt,omitempty"`
}

type diagnosticsLogInfo struct {
	Time    time.Time            `json:"time"`
	Level   string               `json:"level"`
	Message string               `json:"message"`
	Fields  []LogStructuredField `json:"fields,omitempty"`
}

type diagnosticsErrorInfo struct {
	Source  string     `json:"source"`
	Target  string     `json:"target,omitempty"`
	Message string     `json:"message"`
	Time    *time.Time `json:"time,omitempty"`
}

type diagnosticsExport struct {
	GeneratedAt     time.Time                 `json:"generatedAt"`
	RedactionNotice string                    `json:"redactionNotice"`
	Version         render.M                  `json:"version"`
	Service         diagnosticsServiceInfo    `json:"service"`
	Summary         ConfigSummary             `json:"summary"`
	Health          HealthReport              `json:"health"`
	Security        SecurityDiagnostics       `json:"security"`
	ConfigSources   []diagnosticsSourceInfo   `json:"configSources"`
	Providers       []diagnosticsProviderInfo `json:"providers"`
	RecentLogs      []diagnosticsLogInfo      `json:"recentLogs"`
	Audit           []audit.Entry             `json:"audit"`
	Errors          []diagnosticsErrorInfo    `json:"errors"`
}

func exportDiagnostics(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	now := time.Now()
	report := buildHealthReport()
	summary := report.Summary
	manager := configmanager.Current()

	serviceInfo := diagnosticsServiceInfo{
		CurrentConfigSource: summary.CurrentConfigSource,
		GeoAutoUpdate:       summary.GeoAutoUpdate,
		GeoUpdateInterval:   summary.GeoUpdateInterval,
		ExternalUI:          summary.ExternalUI,
		ExternalUIURL:       summary.ExternalUIURL,
		SecretSet:           summary.SecretSet,
	}
	sources := make([]diagnosticsSourceInfo, 0)
	providers := make([]diagnosticsProviderInfo, 0)
	errorsList := make([]diagnosticsErrorInfo, 0)

	if manager != nil {
		serviceInfo.HomeDir = manager.HomeDir()
		serviceInfo.ServicePath = manager.ServicePath()
		serviceInfo.Explicit = manager.IsExplicit()
		serviceInfo.ActiveConfigSource = manager.Service().ActiveConfigSource
		serviceInfo.CurrentConfigSource = manager.CurrentSource()
		if svc := manager.Service(); svc != nil {
			serviceInfo.ProxyEnabled = svc.ProxyEnabled
			serviceInfo.ExternalController = svc.ExternalController
			serviceInfo.ExternalControllerTLS = svc.ExternalControllerTLS
			serviceInfo.ExternalControllerUnix = svc.ExternalControllerUnix
			serviceInfo.ExternalControllerPipe = svc.ExternalControllerPipe
			serviceInfo.ExternalUI = svc.ExternalUI
			serviceInfo.ExternalUIURL = redact.URL(svc.ExternalUIURL)
			serviceInfo.SecretSet = svc.Secret != ""
			if svc.GeoAutoUpdate != nil {
				serviceInfo.GeoAutoUpdate = *svc.GeoAutoUpdate
			}
			if svc.GeoUpdateInterval != nil {
				serviceInfo.GeoUpdateInterval = *svc.GeoUpdateInterval
			}
			if svc.GeoXUrl != nil {
				serviceInfo.GeoXURL = map[string]string{
					"geoip":   redact.URL(svc.GeoXUrl.GeoIp),
					"mmdb":    redact.URL(svc.GeoXUrl.Mmdb),
					"asn":     redact.URL(svc.GeoXUrl.ASN),
					"geosite": redact.URL(svc.GeoXUrl.GeoSite),
				}
			}
		}
		if raw := manager.EffectiveRaw(); raw != nil {
			serviceInfo.GeoMode = raw.GeodataMode
		}
		for _, src := range manager.SourcesStatus() {
			info := diagnosticsSourceInfo{
				Name:           src.Name,
				Type:           src.Type,
				Path:           src.Path,
				URL:            redact.URL(src.URL),
				Active:         src.Active,
				FromCache:      src.FromCache,
				Interval:       src.Interval,
				Timeout:        src.Timeout,
				Size:           src.Size,
				SHA256:         src.SHA256,
				LastError:      redact.Text(src.LastError),
				LastErrorAt:    src.LastErrorAt,
				LastSuccessAt:  src.LastSuccessAt,
				NextRefreshAt:  src.NextRefreshAt,
				HeaderRedacted: len(src.Header) > 0,
			}
			history := make([]diagnosticsSourceError, 0, len(src.ErrorHistory))
			for _, item := range src.ErrorHistory {
				message := redact.Text(item.Error)
				history = append(history, diagnosticsSourceError{Time: item.Time, Error: message})
				errorsList = append(errorsList, diagnosticsErrorInfo{
					Source:  "config-source",
					Target:  src.Name,
					Message: message,
					Time:    &item.Time,
				})
			}
			if len(history) > 0 {
				info.ErrorHistory = history
			}
			if info.LastError != "" {
				errorsList = append(errorsList, diagnosticsErrorInfo{
					Source:  "config-source",
					Target:  src.Name,
					Message: info.LastError,
					Time:    info.LastErrorAt,
				})
			}
			sources = append(sources, info)
		}
	}

	for name, provider := range tunnel.Providers() {
		info := diagnosticsProviderInfo{
			Name:        name,
			Kind:        "proxy",
			Type:        provider.Type().String(),
			VehicleType: provider.VehicleType().String(),
			Count:       provider.Count(),
			TestURL:     redact.URL(provider.HealthCheckURL()),
		}
		if statusProvider, ok := provider.(P.StatusProvider); ok {
			status := statusProvider.Status()
			info.LastError = redact.Text(status.LastError)
			info.LastErrorAt = status.LastErrorAt
			info.LastSuccessAt = status.LastSuccessAt
			info.HealthCheck = status.HealthCheck
			if info.LastError != "" {
				errorsList = append(errorsList, diagnosticsErrorInfo{
					Source:  "provider",
					Target:  name,
					Message: info.LastError,
					Time:    info.LastErrorAt,
				})
			}
		}
		providers = append(providers, info)
	}
	for name, provider := range tunnel.RuleProviders() {
		info := diagnosticsProviderInfo{
			Name:        name,
			Kind:        "rule",
			Type:        provider.Type().String(),
			VehicleType: provider.VehicleType().String(),
			Count:       provider.Count(),
		}
		if statusProvider, ok := provider.(P.StatusProvider); ok {
			status := statusProvider.Status()
			info.LastError = redact.Text(status.LastError)
			info.LastErrorAt = status.LastErrorAt
			info.LastSuccessAt = status.LastSuccessAt
			if info.LastError != "" {
				errorsList = append(errorsList, diagnosticsErrorInfo{
					Source:  "provider",
					Target:  name,
					Message: info.LastError,
					Time:    info.LastErrorAt,
				})
			}
		}
		providers = append(providers, info)
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Name < sources[j].Name })
	sort.Slice(providers, func(i, j int) bool {
		if providers[i].Kind == providers[j].Kind {
			return providers[i].Name < providers[j].Name
		}
		return providers[i].Kind < providers[j].Kind
	})

	// Sanitize health warnings for export.
	for i := range report.Warnings {
		report.Warnings[i].Title = redact.Text(report.Warnings[i].Title)
		report.Warnings[i].Message = redact.Text(report.Warnings[i].Message)
		report.Warnings[i].Target = redact.Text(report.Warnings[i].Target)
		errorsList = append(errorsList, diagnosticsErrorInfo{
			Source:  "health:" + report.Warnings[i].Category,
			Target:  report.Warnings[i].Target,
			Message: report.Warnings[i].Title + ": " + report.Warnings[i].Message,
			Time:    report.Warnings[i].Time,
		})
	}

	logs := make([]diagnosticsLogInfo, 0)
	for _, item := range log.Recent(200) {
		message, fields := splitStructuredLog(item.Payload)
		sanitizedFields := make([]LogStructuredField, 0, len(fields))
		for _, field := range fields {
			sanitizedFields = append(sanitizedFields, LogStructuredField{
				Key:   field.Key,
				Value: redact.Text(field.Value),
			})
		}
		logs = append(logs, diagnosticsLogInfo{
			Time:    item.Time,
			Level:   item.Level,
			Message: redact.Text(message),
			Fields:  sanitizedFields,
		})
	}

	auditEntries, _ := currentAuditStore().List(200, audit.Filter{})
	for _, entry := range auditEntries {
		if entry.Result == "error" {
			errorsList = append(errorsList, diagnosticsErrorInfo{
				Source:  "audit:" + entry.Category,
				Target:  entry.Target,
				Message: redact.Text(entry.Action + ": " + entry.Error),
				Time:    &entry.Time,
			})
		}
	}
	result := diagnosticsExport{
		GeneratedAt:     now,
		RedactionNotice: "URL 用户信息/查询参数、请求头、API 密钥、token、password 与日志中的敏感字段已自动脱敏；不包含完整配置文件与服务器 secret。",
		Version:         buildVersionInfo(),
		Service:         serviceInfo,
		Summary:         summary,
		Health:          report,
		Security:        report.Security,
		ConfigSources:   sources,
		Providers:       providers,
		RecentLogs:      logs,
		Audit:           auditEntries,
		Errors:          errorsList,
	}

	filename := fmt.Sprintf("mihomo-diagnostics-%s.json", now.Format("20060102-150405"))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, filename))
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	err := encoder.Encode(result)
	recordAuditSince(r, start, "maintenance", "diagnostics.export", filename, "导出脱敏诊断信息包", err)
}
