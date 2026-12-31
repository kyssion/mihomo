package executor

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/component/proxystate"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/component/updater"
	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/dns"
	"github.com/metacubex/mihomo/listener"
	"github.com/metacubex/mihomo/listener/tproxy"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

// ProxyPaused reports whether proxy listeners, TUN and transparent proxy rules
// are currently paused.
func ProxyPaused() bool {
	mux.Lock()
	defer mux.Unlock()
	return proxyPaused
}

// ProxyStatus distinguishes a running control plane from working proxy
// listeners. An empty list is valid for configurations without inbounds.
type ProxyStatus struct {
	Enabled bool     `json:"enabled"`
	Paused  bool     `json:"paused"`
	Status  string   `json:"status"`
	Ready   []string `json:"ready,omitempty"`
	Failed  []string `json:"failed,omitempty"`
}

func GetProxyStatus() ProxyStatus {
	mux.Lock()
	defer mux.Unlock()
	return proxyStatusLocked()
}

func proxyStatusLocked() ProxyStatus {
	if currentConfig == nil {
		return listenerStatusLocked(nil)
	}
	return listenerStatusLocked(currentConfig.General)
}

func listenerStatusLocked(g *config.General) ProxyStatus {
	status := ProxyStatus{Enabled: !proxyPaused, Paused: proxyPaused, Status: "ok"}
	if proxyPaused || g == nil {
		return status
	}
	add := func(name string, ready bool) {
		if ready {
			status.Ready = append(status.Ready, name)
		} else {
			status.Failed = append(status.Failed, name)
		}
	}
	port := func(name string, requested, actual int) {
		if requested != 0 {
			add(fmt.Sprintf("%s:%d", name, requested), requested == actual)
		}
	}
	ports := listener.GetPorts()
	port("HTTP", g.Port, ports.Port)
	port("SOCKS", g.SocksPort, ports.SocksPort)
	port("Mixed", g.MixedPort, ports.MixedPort)
	port("Redir", g.RedirPort, ports.RedirPort)
	port("TProxy", g.TProxyPort, ports.TProxyPort)
	if g.Tun.Enable {
		add("TUN", listener.GetTunConf().Enable)
	}
	if g.TuicServer.Enable {
		add("TUIC", listener.GetTuicConf().Enable)
	}
	if g.ShadowSocksConfig != "" {
		add("Shadowsocks", ports.ShadowSocksConfig != "")
	}
	if g.VmessConfig != "" {
		add("VMess", ports.VmessConfig != "")
	}
	for name := range currentConfig.Listeners {
		add(name, listener.InboundListening(name))
	}
	for _, t := range currentConfig.Tunnels {
		for _, network := range t.Network {
			add(network+"/"+t.Address, listener.TunnelListening(t, network))
		}
	}
	// A working DNS server cannot compensate for a failed proxy ingress.
	proxyReady, proxyFailed := len(status.Ready), len(status.Failed)
	if addr := dnsListenAddress(); addr != "" {
		tcp, udp := dns.ListenerStatus(addr)
		add("DNS/TCP "+addr, tcp)
		add("DNS/UDP "+addr, udp)
	}
	sort.Strings(status.Ready)
	sort.Strings(status.Failed)
	if len(status.Failed) > 0 {
		status.Status = "partial"
		if len(status.Ready) == 0 || (proxyFailed > 0 && proxyReady == 0) {
			status.Status = "error"
		}
	}
	return status
}

// SetProxyEnabledInitial sets the initial proxy state before any config is
// applied (used at process startup).
func SetProxyEnabledInitial(enabled bool) {
	mux.Lock()
	proxyPaused = !enabled
	proxystate.SetPaused(proxyPaused)
	mux.Unlock()
}

// SetProxyEnabled enables or pauses proxy capabilities. The external
// controller / API server is left untouched and stays available in both states.
func SetProxyEnabled(enabled bool) error {
	mux.Lock()
	defer mux.Unlock()
	if enabled {
		return resumeProxyLocked()
	}
	return pauseProxyLocked()
}

func pauseProxyLocked() error {
	if proxyPaused {
		return nil
	}
	proxyPaused = true
	proxystate.SetPaused(true)
	updater.RegisterGeoUpdater()
	tunnel.OnSuspend()
	stopNTP()
	listener.CloseAllProxyListeners(tunnel.Tunnel)
	tproxy.CleanupTProxyIPTables()
	dns.ReCreateServer("", nil, nil)
	closeAllProxyConnections()
	log.Warnln("[Proxy] proxy paused; control plane API and Web console remain available")
	return nil
}

func resumeProxyLocked() error {
	if !proxyPaused && len(proxyStatusLocked().Failed) == 0 {
		return nil
	}
	if currentConfig == nil || currentConfig.General == nil {
		return errors.New("configuration is not initialized")
	}
	cfg := currentConfig
	resuming := proxyPaused
	if resuming {
		proxyPaused = false
		updateDNS(cfg.DNS, cfg.General.IPv6)
		tunnel.OnInnerLoading()
		loadProvider(cfg.Providers, true)
		loadProvider(cfg.RuleProviders, true)
		updateNTP(cfg.NTP)
	} else if dnsListenAddress() != "" {
		startDNSListeners(cfg.DNS)
	}
	updateListeners(cfg.General, cfg.Listeners, true)
	updateTun(cfg.General)
	updateTunnels(cfg.Tunnels)
	status := proxyStatusLocked()
	if status.Status == "error" {
		if resuming {
			_ = pauseProxyLocked()
		}
		return fmt.Errorf("无法启动监听 %s，请检查端口占用和权限", strings.Join(status.Failed, ", "))
	}
	if cfg.General.TProxyPort == 0 || listener.GetPorts().TProxyPort == cfg.General.TProxyPort {
		updateIPTables(cfg)
	}
	if !resuming {
		return nil
	}
	proxystate.SetPaused(false)
	tunnel.OnRunning()
	updater.RegisterGeoUpdater()
	updater.DefaultUiUpdater.AutoDownloadUI()
	log.Infoln("[Proxy] proxy resumed")
	return nil
}

func closeAllProxyConnections() {
	statistic.DefaultManager.Range(func(c statistic.Tracker) bool {
		_ = c.Close()
		return true
	})
}

// SnapshotGeneral returns a copy of the effective general configuration so
// callers can roll back a runtime patch when persistence fails.
func SnapshotGeneral() *config.General {
	mux.Lock()
	defer mux.Unlock()
	if currentConfig == nil || currentConfig.General == nil {
		return nil
	}
	return cloneGeneral(currentConfig.General)
}

// RestoreGeneral reapplies a previously snapshotted general configuration.
func RestoreGeneral(before *config.General) error {
	if before == nil {
		return errors.New("nil general snapshot")
	}
	restored := cloneGeneral(before)
	if restored == nil {
		return errors.New("empty general snapshot")
	}
	mux.Lock()
	defer mux.Unlock()
	if currentConfig == nil {
		return errors.New("configuration is not initialized")
	}
	applyListenerPatchLocked(restored)
	commitGeneralPatchLocked(restored)
	return nil
}

// PatchGeneral mutates the effective general configuration, applies runtime
// settings and records the result so changes made while paused take effect on
// resume. Listener recreation is skipped while proxy is paused.
func PatchGeneral(patch func(general *config.General)) error {
	mux.Lock()
	defer mux.Unlock()
	if currentConfig == nil || currentConfig.General == nil {
		return errors.New("configuration is not initialized")
	}
	before := currentConfig.General
	previous := proxyStatusLocked()
	general := getGeneralRuntime()
	if proxyPaused || len(previous.Failed) > 0 {
		// A failed bind must not erase the desired port on unrelated patches.
		applyPausedGeneral(general, currentConfig.General)
	}
	patch(general)
	applyListenerPatchLocked(general)
	// An unrelated edit may leave an existing failed listener unchanged.
	// Newly failed listeners must prevent persistence of the entire patch.
	if err := newListenerFailure(previous, listenerStatusLocked(general)); err != nil {
		applyListenerPatchLocked(before)
		return err
	}
	commitGeneralPatchLocked(general)
	return nil
}

func newListenerFailure(previous, next ProxyStatus) error {
	for _, name := range next.Failed {
		if i := sort.SearchStrings(previous.Failed, name); i == len(previous.Failed) || previous.Failed[i] != name {
			return fmt.Errorf("无法启动监听 %s，请检查端口占用和权限", name)
		}
	}
	return nil
}

func applyListenerPatchLocked(general *config.General) {
	applyListenerSettings(general)
	if !proxyPaused {
		recreateListeners(general)
		updateTun(general)
	}
}

func commitGeneralPatchLocked(general *config.General) {
	if tunnel.IsSniffing() != general.Sniffing {
		tunnel.SetSniffing(general.Sniffing)
	}
	if dialer.GetTcpConcurrent() != general.TCPConcurrent {
		dialer.SetTcpConcurrent(general.TCPConcurrent)
	}
	if dialer.DefaultInterface.Load() != general.Interface {
		dialer.DefaultInterface.Store(general.Interface)
	}
	if tunnel.Mode() != general.Mode {
		tunnel.SetMode(general.Mode)
	}
	if tunnel.FindProcessMode() != general.FindProcessMode {
		tunnel.SetFindProcessMode(general.FindProcessMode)
	}
	if log.Level() != general.LogLevel {
		log.SetLevel(general.LogLevel)
	}
	if resolver.Current().DisableIPv6 != !general.IPv6 {
		updateDNS(currentConfig.DNS, general.IPv6)
	}
	updater.SetGeoAutoUpdate(general.GeoAutoUpdate)
	updater.SetGeoUpdateInterval(general.GeoUpdateInterval)
	updater.RegisterGeoUpdater()

	currentConfig.General = cloneGeneral(general)
}

func applyPausedGeneral(general, desired *config.General) {
	general.Port = desired.Port
	general.SocksPort = desired.SocksPort
	general.RedirPort = desired.RedirPort
	general.TProxyPort = desired.TProxyPort
	general.MixedPort = desired.MixedPort
	general.Tun = cloneValue(desired.Tun)
	general.TuicServer = cloneValue(desired.TuicServer)
	general.ShadowSocksConfig = desired.ShadowSocksConfig
	general.VmessConfig = desired.VmessConfig
}

func cloneGeneral(g *config.General) *config.General {
	if g == nil {
		return nil
	}
	return cloneValuePtr(g)
}

func cloneValuePtr[T any](v *T) *T {
	if v == nil {
		return nil
	}
	data, err := json.Marshal(v)
	if err == nil {
		out := new(T)
		if err = json.Unmarshal(data, out); err == nil {
			return out
		}
	}
	clone := *v
	return &clone
}

func cloneValue[T any](v T) T {
	data, err := json.Marshal(v)
	if err == nil {
		var out T
		if err = json.Unmarshal(data, &out); err == nil {
			return out
		}
	}
	return v
}
