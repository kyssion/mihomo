package route

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/metacubex/mihomo/component/process"
	"github.com/metacubex/mihomo/component/updater"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/executor"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/listener/sing"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

func configRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", getConfigs)
	r.Get("/proxy", getProxyControl)
	r.Get("/summary", getConfigSummary)
	r.Get("/health", getConfigHealth)
	r.Post("/diff", diffConfigs)
	if !embedMode { // disallow update/patch configs in embed mode
		r.Put("/", updateConfigs)
		r.Post("/geo", updateGeoDatabases)
		r.Post("/validate", validateConfigs)
		r.Patch("/", patchConfigs)
		r.Post("/reset", resetConfigs)
		r.Put("/proxy", updateProxyControl)
	}
	return r
}

type configSchema struct {
	Port              *int                     `json:"port"`
	SocksPort         *int                     `json:"socks-port"`
	RedirPort         *int                     `json:"redir-port"`
	TProxyPort        *int                     `json:"tproxy-port"`
	MixedPort         *int                     `json:"mixed-port"`
	Tun               *tunSchema               `json:"tun"`
	TuicServer        *tuicServerSchema        `json:"tuic-server"`
	ShadowSocksConfig *string                  `json:"ss-config"`
	VmessConfig       *string                  `json:"vmess-config"`
	AllowLan          *bool                    `json:"allow-lan"`
	SkipAuthPrefixes  *[]netip.Prefix          `json:"skip-auth-prefixes"`
	LanAllowedIPs     *[]netip.Prefix          `json:"lan-allowed-ips"`
	LanDisAllowedIPs  *[]netip.Prefix          `json:"lan-disallowed-ips"`
	BindAddress       *string                  `json:"bind-address"`
	Mode              *tunnel.TunnelMode       `json:"mode"`
	LogLevel          *log.LogLevel            `json:"log-level"`
	IPv6              *bool                    `json:"ipv6"`
	Sniffing          *bool                    `json:"sniffing"`
	TcpConcurrent     *bool                    `json:"tcp-concurrent"`
	FindProcessMode   *process.FindProcessMode `json:"find-process-mode"`
	InterfaceName     *string                  `json:"interface-name"`
	GeoAutoUpdate     *bool                    `json:"geo-auto-update"`
	GeoUpdateInterval *int                     `json:"geo-update-interval"`
}

func configPatchDetail(general *configSchema) string {
	if general == nil {
		return "更新通用配置"
	}
	changed := make([]string, 0)
	add := func(name string, changedFlag bool) {
		if changedFlag {
			changed = append(changed, name)
		}
	}
	add("port", general.Port != nil)
	add("socks-port", general.SocksPort != nil)
	add("redir-port", general.RedirPort != nil)
	add("tproxy-port", general.TProxyPort != nil)
	add("mixed-port", general.MixedPort != nil)
	add("tun", general.Tun != nil)
	add("tuic-server", general.TuicServer != nil)
	add("ss-config", general.ShadowSocksConfig != nil)
	add("vmess-config", general.VmessConfig != nil)
	add("allow-lan", general.AllowLan != nil)
	add("skip-auth-prefixes", general.SkipAuthPrefixes != nil)
	add("lan-allowed-ips", general.LanAllowedIPs != nil)
	add("lan-disallowed-ips", general.LanDisAllowedIPs != nil)
	add("bind-address", general.BindAddress != nil)
	add("mode", general.Mode != nil)
	add("log-level", general.LogLevel != nil)
	add("ipv6", general.IPv6 != nil)
	add("sniffing", general.Sniffing != nil)
	add("tcp-concurrent", general.TcpConcurrent != nil)
	add("find-process-mode", general.FindProcessMode != nil)
	add("interface-name", general.InterfaceName != nil)
	add("geo-auto-update", general.GeoAutoUpdate != nil)
	add("geo-update-interval", general.GeoUpdateInterval != nil)
	if len(changed) == 0 {
		return "更新通用配置"
	}
	return "修改字段: " + strings.Join(changed, ", ")
}

type tunSchema struct {
	Enable              *bool       `yaml:"enable" json:"enable"`
	Device              *string     `yaml:"device" json:"device"`
	Stack               *C.TUNStack `yaml:"stack" json:"stack"`
	DNSMode             *string     `yaml:"dns-mode" json:"dns-mode,omitempty"`
	DNSHijack           *[]string   `yaml:"dns-hijack" json:"dns-hijack"`
	AutoRoute           *bool       `yaml:"auto-route" json:"auto-route"`
	AutoDetectInterface *bool       `yaml:"auto-detect-interface" json:"auto-detect-interface"`

	MTU        *uint32 `yaml:"mtu" json:"mtu,omitempty"`
	GSO        *bool   `yaml:"gso" json:"gso,omitempty"`
	GSOMaxSize *uint32 `yaml:"gso-max-size" json:"gso-max-size,omitempty"`
	//Inet4Address           *[]netip.Prefix `yaml:"inet4-address" json:"inet4-address,omitempty"`
	Inet6Address                          *[]netip.Prefix `yaml:"inet6-address" json:"inet6-address,omitempty"`
	IPRoute2TableIndex                    *int            `yaml:"iproute2-table-index" json:"iproute2-table-index,omitempty"`
	IPRoute2RuleIndex                     *int            `yaml:"iproute2-rule-index" json:"iproute2-rule-index,omitempty"`
	AutoRedirect                          *bool           `yaml:"auto-redirect" json:"auto-redirect,omitempty"`
	AutoRedirectInputMark                 *uint32         `yaml:"auto-redirect-input-mark" json:"auto-redirect-input-mark,omitempty"`
	AutoRedirectOutputMark                *uint32         `yaml:"auto-redirect-output-mark" json:"auto-redirect-output-mark,omitempty"`
	AutoRedirectIPRoute2FallbackRuleIndex *int            `yaml:"auto-redirect-iproute2-fallback-rule-index" json:"auto-redirect-iproute2-fallback-rule-index,omitempty"`
	LoopbackAddress                       *[]netip.Addr   `yaml:"loopback-address" json:"loopback-address,omitempty"`
	StrictRoute                           *bool           `yaml:"strict-route" json:"strict-route,omitempty"`
	RouteAddress                          *[]netip.Prefix `yaml:"route-address" json:"route-address,omitempty"`
	RouteAddressSet                       *[]string       `yaml:"route-address-set" json:"route-address-set,omitempty"`
	RouteExcludeAddress                   *[]netip.Prefix `yaml:"route-exclude-address" json:"route-exclude-address,omitempty"`
	RouteExcludeAddressSet                *[]string       `yaml:"route-exclude-address-set" json:"route-exclude-address-set,omitempty"`
	IncludeInterface                      *[]string       `yaml:"include-interface" json:"include-interface,omitempty"`
	ExcludeInterface                      *[]string       `yaml:"exclude-interface" json:"exclude-interface,omitempty"`
	IncludeUID                            *[]uint32       `yaml:"include-uid" json:"include-uid,omitempty"`
	IncludeUIDRange                       *[]string       `yaml:"include-uid-range" json:"include-uid-range,omitempty"`
	ExcludeUID                            *[]uint32       `yaml:"exclude-uid" json:"exclude-uid,omitempty"`
	ExcludeUIDRange                       *[]string       `yaml:"exclude-uid-range" json:"exclude-uid-range,omitempty"`
	ExcludeSrcPort                        *[]uint16       `yaml:"exclude-src-port" json:"exclude-src-port,omitempty"`
	ExcludeSrcPortRange                   *[]string       `yaml:"exclude-src-port-range" json:"exclude-src-port-range,omitempty"`
	ExcludeDstPort                        *[]uint16       `yaml:"exclude-dst-port" json:"exclude-dst-port,omitempty"`
	ExcludeDstPortRange                   *[]string       `yaml:"exclude-dst-port-range" json:"exclude-dst-port-range,omitempty"`
	IncludeAndroidUser                    *[]int          `yaml:"include-android-user" json:"include-android-user,omitempty"`
	IncludePackage                        *[]string       `yaml:"include-package" json:"include-package,omitempty"`
	ExcludePackage                        *[]string       `yaml:"exclude-package" json:"exclude-package,omitempty"`
	IncludeMACAddress                     *[]string       `yaml:"include-mac-address" json:"include-mac-address,omitempty"`
	ExcludeMACAddress                     *[]string       `yaml:"exclude-mac-address" json:"exclude-mac-address,omitempty"`
	EndpointIndependentNat                *bool           `yaml:"endpoint-independent-nat" json:"endpoint-independent-nat,omitempty"`
	UDPTimeout                            *int64          `yaml:"udp-timeout" json:"udp-timeout,omitempty"`
	ICMPTimeout                           *int64          `yaml:"icmp-timeout" json:"icmp-timeout,omitempty"`
	DisableICMPForwarding                 *bool           `yaml:"disable-icmp-forwarding" json:"disable-icmp-forwarding,omitempty"`
	CongestionController                  *string         `yaml:"congestion-controller" json:"congestion-controller,omitempty"`
	FileDescriptor                        *int            `yaml:"file-descriptor" json:"file-descriptor"`

	Inet4RouteAddress        *[]netip.Prefix `yaml:"inet4-route-address" json:"inet4-route-address,omitempty"`
	Inet6RouteAddress        *[]netip.Prefix `yaml:"inet6-route-address" json:"inet6-route-address,omitempty"`
	Inet4RouteExcludeAddress *[]netip.Prefix `yaml:"inet4-route-exclude-address" json:"inet4-route-exclude-address,omitempty"`
	Inet6RouteExcludeAddress *[]netip.Prefix `yaml:"inet6-route-exclude-address" json:"inet6-route-exclude-address,omitempty"`

	// darwin special config
	RecvMsgX *bool `yaml:"recvmsgx" json:"recvmsgx,omitempty"`
	SendMsgX *bool `yaml:"sendmsgx" json:"sendmsgx,omitempty"`

	// gvisor special config (Non-public option; do not include it in the document.)
	ProcessorsPerChannel *int `yaml:"processors-per-channel" json:"processors-per-channel,omitempty"`
}

type tuicServerSchema struct {
	Enable                *bool              `yaml:"enable" json:"enable"`
	Listen                *string            `yaml:"listen" json:"listen"`
	Token                 *[]string          `yaml:"token" json:"token"`
	Users                 *map[string]string `yaml:"users" json:"users,omitempty"`
	Certificate           *string            `yaml:"certificate" json:"certificate"`
	PrivateKey            *string            `yaml:"private-key" json:"private-key"`
	ClientAuthType        *string            `yaml:"client-auth-type" json:"client-auth-type,omitempty"`
	ClientAuthCert        *string            `yaml:"client-auth-cert" json:"client-auth-cert,omitempty"`
	EchKey                *string            `yaml:"ech-key" json:"ech-key"`
	CongestionController  *string            `yaml:"congestion-controller" json:"congestion-controller,omitempty"`
	MaxIdleTime           *int               `yaml:"max-idle-time" json:"max-idle-time,omitempty"`
	AuthenticationTimeout *int               `yaml:"authentication-timeout" json:"authentication-timeout,omitempty"`
	ALPN                  *[]string          `yaml:"alpn" json:"alpn,omitempty"`
	MaxUdpRelayPacketSize *int               `yaml:"max-udp-relay-packet-size" json:"max-udp-relay-packet-size,omitempty"`
	MaxDatagramFrameSize  *int               `yaml:"max-datagram-frame-size" json:"max-datagram-frame-size,omitempty"`
	CWND                  *int               `yaml:"cwnd" json:"cwnd,omitempty"`
	BBRProfile            *string            `yaml:"bbr-profile" json:"bbr-profile,omitempty"`
	MuxOption             *sing.MuxOption    `yaml:"mux-option" json:"mux-option,omitempty"`
}

func getConfigs(w http.ResponseWriter, r *http.Request) {
	general := executor.GetGeneral()
	render.JSON(w, r, general)
}

func proxyControlResponse() render.M {
	paused := executor.ProxyPaused()
	return render.M{
		"enabled": !paused,
		"paused":  paused,
	}
}

func getProxyControl(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, proxyControlResponse())
}

func configErrorStatus(err error, fallback int) int {
	if errors.Is(err, configmanager.ErrPreviewExpired) {
		return http.StatusConflict
	}
	return fallback
}

func resetConfigs(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
	defer cancel()
	if err := m.BackupBeforeReload(); err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config", "config.reload", "active-source", "重新加载当前配置源前备份失败", err)
		return
	}
	if err := m.ReloadPreview(ctx, r.URL.Query().Get("preview")); err != nil {
		render.Status(r, configErrorStatus(err, http.StatusBadGateway))
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config", "config.reload", "active-source", "重新加载当前配置源失败", err)
		return
	}
	closeAllActiveConnections()
	recordAudit(r, "config", "config.reload", "active-source", "重新加载当前配置源", nil)
	render.JSON(w, r, render.M{"status": "ok"})
}

func updateProxyControl(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var req struct {
		Enabled *bool `json:"enabled"`
	}
	if err := render.DecodeJSON(r.Body, &req); err != nil || req.Enabled == nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	if err := m.SetProxyEnabled(*req.Enabled); err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "proxy", "proxy.toggle", "runtime", fmt.Sprintf("切换代理状态为 enabled=%v 失败", *req.Enabled), err)
		return
	}
	resp := proxyControlResponse()
	resp["status"] = "ok"
	recordAudit(r, "proxy", "proxy.toggle", "runtime", fmt.Sprintf("代理状态切换为 %s", map[bool]string{true: "运行中", false: "已暂停"}[*req.Enabled]), nil)
	render.JSON(w, r, resp)
}

func pointerOrDefaultTun(p *tunSchema, def LC.Tun) LC.Tun {
	if p != nil {
		if p.Enable != nil {
			def.Enable = *p.Enable
		}
		if p.Device != nil {
			def.Device = *p.Device
		}
		if p.Stack != nil {
			def.Stack = *p.Stack
		}
		if p.DNSMode != nil {
			def.DNSMode = *p.DNSMode
		}
		if p.DNSHijack != nil {
			def.DNSHijack = *p.DNSHijack
		}
		if p.AutoRoute != nil {
			def.AutoRoute = *p.AutoRoute
		}
		if p.AutoDetectInterface != nil {
			def.AutoDetectInterface = *p.AutoDetectInterface
		}
		if p.MTU != nil {
			def.MTU = *p.MTU
		}
		if p.GSO != nil {
			def.GSO = *p.GSO
		}
		if p.GSOMaxSize != nil {
			def.GSOMaxSize = *p.GSOMaxSize
		}
		//if p.Inet4Address != nil {
		//	def.Inet4Address = *p.Inet4Address
		//}
		if p.Inet6Address != nil {
			def.Inet6Address = *p.Inet6Address
		}
		if p.IPRoute2TableIndex != nil {
			def.IPRoute2TableIndex = *p.IPRoute2TableIndex
		}
		if p.IPRoute2RuleIndex != nil {
			def.IPRoute2RuleIndex = *p.IPRoute2RuleIndex
		}
		if p.AutoRedirect != nil {
			def.AutoRedirect = *p.AutoRedirect
		}
		if p.AutoRedirectInputMark != nil {
			def.AutoRedirectInputMark = *p.AutoRedirectInputMark
		}
		if p.AutoRedirectOutputMark != nil {
			def.AutoRedirectOutputMark = *p.AutoRedirectOutputMark
		}
		if p.AutoRedirectIPRoute2FallbackRuleIndex != nil {
			def.AutoRedirectIPRoute2FallbackRuleIndex = *p.AutoRedirectIPRoute2FallbackRuleIndex
		}
		if p.LoopbackAddress != nil {
			def.LoopbackAddress = *p.LoopbackAddress
		}
		if p.StrictRoute != nil {
			def.StrictRoute = *p.StrictRoute
		}
		if p.RouteAddress != nil {
			def.RouteAddress = *p.RouteAddress
		}
		if p.RouteAddressSet != nil {
			def.RouteAddressSet = *p.RouteAddressSet
		}
		if p.RouteExcludeAddress != nil {
			def.RouteExcludeAddress = *p.RouteExcludeAddress
		}
		if p.RouteExcludeAddressSet != nil {
			def.RouteExcludeAddressSet = *p.RouteExcludeAddressSet
		}
		if p.Inet4RouteAddress != nil {
			def.Inet4RouteAddress = *p.Inet4RouteAddress
		}
		if p.Inet6RouteAddress != nil {
			def.Inet6RouteAddress = *p.Inet6RouteAddress
		}
		if p.Inet4RouteExcludeAddress != nil {
			def.Inet4RouteExcludeAddress = *p.Inet4RouteExcludeAddress
		}
		if p.Inet6RouteExcludeAddress != nil {
			def.Inet6RouteExcludeAddress = *p.Inet6RouteExcludeAddress
		}
		if p.IncludeInterface != nil {
			def.IncludeInterface = *p.IncludeInterface
		}
		if p.ExcludeInterface != nil {
			def.ExcludeInterface = *p.ExcludeInterface
		}
		if p.IncludeUID != nil {
			def.IncludeUID = *p.IncludeUID
		}
		if p.IncludeUIDRange != nil {
			def.IncludeUIDRange = *p.IncludeUIDRange
		}
		if p.ExcludeUID != nil {
			def.ExcludeUID = *p.ExcludeUID
		}
		if p.ExcludeUIDRange != nil {
			def.ExcludeUIDRange = *p.ExcludeUIDRange
		}
		if p.ExcludeSrcPort != nil {
			def.ExcludeSrcPort = *p.ExcludeSrcPort
		}
		if p.ExcludeSrcPortRange != nil {
			def.ExcludeSrcPortRange = *p.ExcludeSrcPortRange
		}
		if p.ExcludeDstPort != nil {
			def.ExcludeDstPort = *p.ExcludeDstPort
		}
		if p.ExcludeDstPortRange != nil {
			def.ExcludeDstPortRange = *p.ExcludeDstPortRange
		}
		if p.IncludeAndroidUser != nil {
			def.IncludeAndroidUser = *p.IncludeAndroidUser
		}
		if p.IncludePackage != nil {
			def.IncludePackage = *p.IncludePackage
		}
		if p.ExcludePackage != nil {
			def.ExcludePackage = *p.ExcludePackage
		}
		if p.IncludeMACAddress != nil {
			def.IncludeMACAddress = *p.IncludeMACAddress
		}
		if p.ExcludeMACAddress != nil {
			def.ExcludeMACAddress = *p.ExcludeMACAddress
		}
		if p.EndpointIndependentNat != nil {
			def.EndpointIndependentNat = *p.EndpointIndependentNat
		}
		if p.UDPTimeout != nil {
			def.UDPTimeout = *p.UDPTimeout
		}
		if p.ICMPTimeout != nil {
			def.ICMPTimeout = *p.ICMPTimeout
		}
		if p.DisableICMPForwarding != nil {
			def.DisableICMPForwarding = *p.DisableICMPForwarding
		}
		if p.CongestionController != nil {
			def.CongestionController = *p.CongestionController
		}
		if p.FileDescriptor != nil {
			def.FileDescriptor = *p.FileDescriptor
		}
		if p.RecvMsgX != nil {
			def.RecvMsgX = *p.RecvMsgX
		}
		if p.SendMsgX != nil {
			def.SendMsgX = *p.SendMsgX
		}
		if p.ProcessorsPerChannel != nil {
			def.ProcessorsPerChannel = *p.ProcessorsPerChannel
		}
	}
	return def
}

func pointerOrDefaultTuicServer(p *tuicServerSchema, def LC.TuicServer) LC.TuicServer {
	if p != nil {
		if p.Enable != nil {
			def.Enable = *p.Enable
		}
		if p.Listen != nil {
			def.Listen = *p.Listen
		}
		if p.Token != nil {
			def.Token = *p.Token
		}
		if p.Users != nil {
			def.Users = *p.Users
		}
		if p.Certificate != nil {
			def.Certificate = *p.Certificate
		}
		if p.PrivateKey != nil {
			def.PrivateKey = *p.PrivateKey
		}
		if p.ClientAuthType != nil {
			def.ClientAuthType = *p.ClientAuthType
		}
		if p.ClientAuthCert != nil {
			def.ClientAuthCert = *p.ClientAuthCert
		}
		if p.EchKey != nil {
			def.EchKey = *p.EchKey
		}
		if p.CongestionController != nil {
			def.CongestionController = *p.CongestionController
		}
		if p.MaxIdleTime != nil {
			def.MaxIdleTime = *p.MaxIdleTime
		}
		if p.AuthenticationTimeout != nil {
			def.AuthenticationTimeout = *p.AuthenticationTimeout
		}
		if p.ALPN != nil {
			def.ALPN = *p.ALPN
		}
		if p.MaxUdpRelayPacketSize != nil {
			def.MaxUdpRelayPacketSize = *p.MaxUdpRelayPacketSize
		}
		if p.MaxDatagramFrameSize != nil {
			def.MaxDatagramFrameSize = *p.MaxDatagramFrameSize
		}
		if p.CWND != nil {
			def.CWND = *p.CWND
		}
		if p.BBRProfile != nil {
			def.BBRProfile = *p.BBRProfile
		}
		if p.MuxOption != nil {
			def.MuxOption = *p.MuxOption
		}
	}
	return def
}

func ptr[T any](v T) *T { return &v }

func persistLocalOverrides(svc *config.ServiceConfig, patch *configSchema, effective *config.General) {
	if patch.Port != nil {
		svc.Port = ptr(*patch.Port)
		svc.MarkOverride("port")
	}
	if patch.SocksPort != nil {
		svc.SocksPort = ptr(*patch.SocksPort)
		svc.MarkOverride("socks-port")
	}
	if patch.RedirPort != nil {
		svc.RedirPort = ptr(*patch.RedirPort)
		svc.MarkOverride("redir-port")
	}
	if patch.TProxyPort != nil {
		svc.TProxyPort = ptr(*patch.TProxyPort)
		svc.MarkOverride("tproxy-port")
	}
	if patch.MixedPort != nil {
		svc.MixedPort = ptr(*patch.MixedPort)
		svc.MarkOverride("mixed-port")
	}
	if patch.Tun != nil {
		svc.Tun = config.RawTunFromEffective(effective.Tun)
		svc.MarkOverride("tun")
	}
	if patch.TuicServer != nil {
		svc.TuicServer = config.RawTuicServerFromEffective(effective.TuicServer)
		svc.MarkOverride("tuic-server")
	}
	if patch.ShadowSocksConfig != nil {
		svc.ShadowSocksConfig = ptr(*patch.ShadowSocksConfig)
		svc.MarkOverride("ss-config")
	}
	if patch.VmessConfig != nil {
		svc.VmessConfig = ptr(*patch.VmessConfig)
		svc.MarkOverride("vmess-config")
	}
	if patch.AllowLan != nil {
		svc.AllowLan = ptr(*patch.AllowLan)
		svc.MarkOverride("allow-lan")
	}
	if patch.SkipAuthPrefixes != nil {
		svc.SkipAuthPrefixes = ptr(*patch.SkipAuthPrefixes)
		svc.MarkOverride("skip-auth-prefixes")
	}
	if patch.LanAllowedIPs != nil {
		svc.LanAllowedIPs = ptr(*patch.LanAllowedIPs)
		svc.MarkOverride("lan-allowed-ips")
	}
	if patch.LanDisAllowedIPs != nil {
		svc.LanDisAllowedIPs = ptr(*patch.LanDisAllowedIPs)
		svc.MarkOverride("lan-disallowed-ips")
	}
	if patch.BindAddress != nil {
		svc.BindAddress = ptr(*patch.BindAddress)
		svc.MarkOverride("bind-address")
	}
	if patch.Mode != nil {
		svc.Mode = ptr(*patch.Mode)
		svc.MarkOverride("mode")
	}
	if patch.LogLevel != nil {
		svc.LogLevel = ptr(*patch.LogLevel)
		svc.MarkOverride("log-level")
	}
	if patch.IPv6 != nil {
		svc.IPv6 = ptr(*patch.IPv6)
		svc.MarkOverride("ipv6")
	}
	if patch.Sniffing != nil {
		svc.SnifferEnabled = ptr(*patch.Sniffing)
		svc.MarkOverride("sniffer-enabled")
		if svc.Sniffer != nil {
			svc.Sniffer.Enable = *patch.Sniffing
			svc.MarkOverride("sniffer")
		}
	}
	if patch.TcpConcurrent != nil {
		svc.TCPConcurrent = ptr(*patch.TcpConcurrent)
		svc.MarkOverride("tcp-concurrent")
	}
	if patch.FindProcessMode != nil {
		svc.FindProcessMode = ptr(*patch.FindProcessMode)
		svc.MarkOverride("find-process-mode")
	}
	if patch.InterfaceName != nil {
		svc.Interface = ptr(*patch.InterfaceName)
		svc.MarkOverride("interface-name")
	}
	if patch.GeoAutoUpdate != nil {
		svc.GeoAutoUpdate = ptr(*patch.GeoAutoUpdate)
		svc.MarkOverride("geo-auto-update")
	}
	if patch.GeoUpdateInterval != nil {
		svc.GeoUpdateInterval = ptr(*patch.GeoUpdateInterval)
		svc.MarkOverride("geo-update-interval")
	}
}

func validateGeneralPatch(patch *configSchema) error {
	checkPort := func(name string, port *int) error {
		if port == nil {
			return nil
		}
		if *port < 0 || *port > 65535 {
			return fmt.Errorf("%s must be between 0 and 65535", name)
		}
		return nil
	}
	for name, port := range map[string]*int{
		"port":        patch.Port,
		"socks-port":  patch.SocksPort,
		"redir-port":  patch.RedirPort,
		"tproxy-port": patch.TProxyPort,
		"mixed-port":  patch.MixedPort,
	} {
		if err := checkPort(name, port); err != nil {
			return err
		}
	}
	if patch.Mode != nil {
		switch *patch.Mode {
		case tunnel.Global, tunnel.Rule, tunnel.Direct:
		default:
			return fmt.Errorf("invalid mode %d", *patch.Mode)
		}
	}
	if patch.LogLevel != nil {
		switch *patch.LogLevel {
		case log.DEBUG, log.INFO, log.WARNING, log.ERROR, log.SILENT:
		default:
			return fmt.Errorf("invalid log-level %d", *patch.LogLevel)
		}
	}
	if patch.FindProcessMode != nil {
		switch *patch.FindProcessMode {
		case process.FindProcessStrict, process.FindProcessAlways, process.FindProcessOff:
		default:
			return fmt.Errorf("invalid find-process-mode %d", *patch.FindProcessMode)
		}
	}
	if patch.GeoUpdateInterval != nil && *patch.GeoUpdateInterval < 1 {
		return fmt.Errorf("geo-update-interval must be >= 1")
	}
	if patch.Tun != nil {
		if patch.Tun.Stack != nil {
			switch *patch.Tun.Stack {
			case C.TunGvisor, C.TunSystem, C.TunMixed, C.TunMips:
			default:
				return fmt.Errorf("invalid tun stack %d", *patch.Tun.Stack)
			}
		}
		if err := validateTunNumbers(patch.Tun); err != nil {
			return err
		}
	}
	if patch.TuicServer != nil {
		if err := validateTuicServerNumbers(patch.TuicServer); err != nil {
			return err
		}
	}
	return nil
}

func validateTunNumbers(tun *tunSchema) error {
	nonNegativeInt := func(name string, value *int) error {
		if value != nil && *value < 0 {
			return fmt.Errorf("%s must be >= 0", name)
		}
		return nil
	}
	if err := nonNegativeInt("tun.iproute2-table-index", tun.IPRoute2TableIndex); err != nil {
		return err
	}
	if err := nonNegativeInt("tun.iproute2-rule-index", tun.IPRoute2RuleIndex); err != nil {
		return err
	}
	if err := nonNegativeInt("tun.auto-redirect-iproute2-fallback-rule-index", tun.AutoRedirectIPRoute2FallbackRuleIndex); err != nil {
		return err
	}
	if err := nonNegativeInt("tun.file-descriptor", tun.FileDescriptor); err != nil {
		return err
	}
	if err := nonNegativeInt("tun.processors-per-channel", tun.ProcessorsPerChannel); err != nil {
		return err
	}
	if tun.UDPTimeout != nil && *tun.UDPTimeout < 0 {
		return fmt.Errorf("tun.udp-timeout must be >= 0")
	}
	if tun.ICMPTimeout != nil && *tun.ICMPTimeout < 0 {
		return fmt.Errorf("tun.icmp-timeout must be >= 0")
	}
	if tun.IncludeAndroidUser != nil {
		for index, user := range *tun.IncludeAndroidUser {
			if user < 0 {
				return fmt.Errorf("tun.include-android-user[%d] must be >= 0", index)
			}
		}
	}
	return nil
}

func validateTuicServerNumbers(tuic *tuicServerSchema) error {
	checks := map[string]*int{
		"tuic-server.max-idle-time":             tuic.MaxIdleTime,
		"tuic-server.authentication-timeout":    tuic.AuthenticationTimeout,
		"tuic-server.max-udp-relay-packet-size": tuic.MaxUdpRelayPacketSize,
		"tuic-server.max-datagram-frame-size":   tuic.MaxDatagramFrameSize,
		"tuic-server.cwnd":                      tuic.CWND,
	}
	for name, value := range checks {
		if value != nil && *value < 0 {
			return fmt.Errorf("%s must be >= 0", name)
		}
	}
	return nil
}

func patchConfigs(w http.ResponseWriter, r *http.Request) {
	general := &configSchema{}
	if err := render.DecodeJSON(r.Body, &general); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "config", "config.patch", "runtime", "请求参数无效", err)
		return
	}
	if err := validateGeneralPatch(general); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config", "config.patch", "runtime", configPatchDetail(general), err)
		return
	}
	detail := configPatchDetail(general)
	before := executor.SnapshotGeneral()
	previousMode := executor.GetGeneral().Mode

	var applied *config.General
	err := executor.PatchGeneral(func(current *config.General) {
		if general.Port != nil {
			current.Port = *general.Port
		}
		if general.SocksPort != nil {
			current.SocksPort = *general.SocksPort
		}
		if general.RedirPort != nil {
			current.RedirPort = *general.RedirPort
		}
		if general.TProxyPort != nil {
			current.TProxyPort = *general.TProxyPort
		}
		if general.MixedPort != nil {
			current.MixedPort = *general.MixedPort
		}
		if general.Tun != nil {
			current.Tun = pointerOrDefaultTun(general.Tun, current.Tun)
		}
		if general.TuicServer != nil {
			current.TuicServer = pointerOrDefaultTuicServer(general.TuicServer, current.TuicServer)
		}
		if general.ShadowSocksConfig != nil {
			current.ShadowSocksConfig = *general.ShadowSocksConfig
		}
		if general.VmessConfig != nil {
			current.VmessConfig = *general.VmessConfig
		}
		if general.AllowLan != nil {
			current.AllowLan = *general.AllowLan
		}
		if general.SkipAuthPrefixes != nil {
			current.SkipAuthPrefixes = *general.SkipAuthPrefixes
		}
		if general.LanAllowedIPs != nil {
			current.LanAllowedIPs = *general.LanAllowedIPs
		}
		if general.LanDisAllowedIPs != nil {
			current.LanDisAllowedIPs = *general.LanDisAllowedIPs
		}
		if general.BindAddress != nil {
			current.BindAddress = *general.BindAddress
		}
		if general.Mode != nil {
			current.Mode = *general.Mode
		}
		if general.LogLevel != nil {
			current.LogLevel = *general.LogLevel
		}
		if general.IPv6 != nil {
			current.IPv6 = *general.IPv6
		}
		if general.Sniffing != nil {
			current.Sniffing = *general.Sniffing
		}
		if general.TcpConcurrent != nil {
			current.TCPConcurrent = *general.TcpConcurrent
		}
		if general.FindProcessMode != nil {
			current.FindProcessMode = *general.FindProcessMode
		}
		if general.InterfaceName != nil {
			current.Interface = *general.InterfaceName
		}
		if general.GeoAutoUpdate != nil {
			current.GeoAutoUpdate = *general.GeoAutoUpdate
		}
		if general.GeoUpdateInterval != nil {
			current.GeoUpdateInterval = *general.GeoUpdateInterval
		}
		applied = current
	})
	if err == nil && applied != nil {
		if m := configmanager.Current(); m != nil {
			err = m.UpdateServiceOverrides(func(svc *config.ServiceConfig) {
				persistLocalOverrides(svc, general, applied)
			})
			if err == nil {
				m.SyncEffectiveRaw()
			} else if before != nil {
				if rollbackErr := executor.RestoreGeneral(before); rollbackErr != nil {
					err = fmt.Errorf("%w (rollback runtime config failed: %v)", err, rollbackErr)
				}
			}
		}
	}
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config", "config.patch", "runtime", detail, err)
		return
	}
	if applied != nil && applied.Mode != previousMode {
		// Switching rule/global/direct mode only affects new connections;
		// drop existing ones so mode changes take effect immediately.
		closeAllActiveConnections()
	}
	recordAudit(r, "config", "config.patch", "runtime", detail, nil)

	render.NoContent(w, r)
}

type configUpdateRequest struct {
	Path    string `json:"path"`
	Payload string `json:"payload"`
}

func parseConfigWithService(buf []byte) (*config.Config, error) {
	if m := configmanager.Current(); m != nil {
		if svc := m.Service(); svc != nil {
			return executor.ParseWithBytesAndService(buf, svc)
		}
	}
	return executor.ParseWithBytes(buf)
}

func loadConfigRequestBytes(req *configUpdateRequest) ([]byte, error) {
	if req.Payload != "" {
		return []byte(req.Payload), nil
	}
	path := req.Path
	if path == "" { // default path unneeded any safe check
		path = C.Path.Config()
	} else {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("path is not an absolute path")
		}
		if !C.Path.IsSafePath(path) {
			return nil, C.Path.ErrNotSafePath(path)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("configuration file %s is empty", path)
	}
	return data, nil
}

func parseConfigRequest(req *configUpdateRequest) (*config.Config, error) {
	data, err := loadConfigRequestBytes(req)
	if err != nil {
		return nil, err
	}
	return parseConfigWithService(data)
}

func diffConfigs(w http.ResponseWriter, r *http.Request) {
	m := configmanager.Current()
	if m == nil {
		render.Status(r, http.StatusServiceUnavailable)
		render.JSON(w, r, newError("config manager is not initialized"))
		return
	}
	var req configmanager.DiffRequest
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	diff, err := m.DiffConfig(r.Context(), req)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, diff)
}

func validateConfigs(w http.ResponseWriter, r *http.Request) {
	var req configUpdateRequest
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	if _, err := parseConfigRequest(&req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		return
	}
	render.JSON(w, r, render.M{"status": "ok"})
}

func updateConfigs(w http.ResponseWriter, r *http.Request) {
	var req configUpdateRequest
	if err := render.DecodeJSON(r.Body, &req); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}

	force := r.URL.Query().Get("force") == "true"
	data, err := loadConfigRequestBytes(&req)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config", "config.apply", "runtime", "应用临时 YAML 配置失败", err)
		return
	}
	apply := func(data []byte, svc *config.ServiceConfig) error {
		cfg, err := executor.ParseWithBytesAndService(data, svc)
		if err != nil {
			return err
		}
		executor.ApplyConfig(cfg, force)
		return nil
	}
	id := r.URL.Query().Get("preview")
	if m := configmanager.Current(); m != nil {
		path := req.Path
		if req.Payload == "" && path == "" {
			path = C.Path.Config()
		}
		err = m.ApplyTemporary(id, path, data, apply)
	} else if id != "" {
		err = configmanager.ErrPreviewExpired
	} else {
		err = apply(data, nil)
	}
	if err != nil {
		render.Status(r, configErrorStatus(err, http.StatusBadRequest))
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "config", "config.apply", "runtime", "应用临时 YAML 配置失败", err)
		return
	}
	closeAllActiveConnections()
	target := "temporary-yaml"
	if req.Path != "" {
		target = req.Path
	}
	recordAudit(r, "config", "config.apply", target, fmt.Sprintf("临时应用 Clash YAML（force=%v）", force), nil)
	render.NoContent(w, r)
}

func updateGeoDatabases(w http.ResponseWriter, r *http.Request) {
	err := updater.UpdateGeoDatabases()
	if err != nil {
		log.Errorln("[GEO] update GEO databases failed: %v", err)
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "maintenance", "maintenance.geo-update", "geo-databases", "更新 Geo 数据库失败", err)
		return
	}
	recordAudit(r, "maintenance", "maintenance.geo-update", "geo-databases", "更新 Geo 数据库", nil)
	render.NoContent(w, r)
}
