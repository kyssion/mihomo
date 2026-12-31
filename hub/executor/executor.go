package executor

import (
	"fmt"
	"net"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/inbound"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/component/auth"
	"github.com/metacubex/mihomo/component/ca"
	"github.com/metacubex/mihomo/component/dialer"
	"github.com/metacubex/mihomo/component/geodata"
	mihomoHttp "github.com/metacubex/mihomo/component/http"
	"github.com/metacubex/mihomo/component/iface"
	"github.com/metacubex/mihomo/component/keepalive"
	"github.com/metacubex/mihomo/component/profile"
	"github.com/metacubex/mihomo/component/profile/cachefile"
	"github.com/metacubex/mihomo/component/proxystate"
	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/component/resource"
	"github.com/metacubex/mihomo/component/sniffer"
	"github.com/metacubex/mihomo/component/trie"
	"github.com/metacubex/mihomo/component/updater"
	"github.com/metacubex/mihomo/config"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	snifferTypes "github.com/metacubex/mihomo/constant/sniffer"
	"github.com/metacubex/mihomo/dns"
	"github.com/metacubex/mihomo/listener"
	authStore "github.com/metacubex/mihomo/listener/auth"
	LC "github.com/metacubex/mihomo/listener/config"
	"github.com/metacubex/mihomo/listener/inner"
	"github.com/metacubex/mihomo/listener/tproxy"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/ntp/ntp"
	"github.com/metacubex/mihomo/tunnel"

	"golang.org/x/exp/slices"
)

var (
	mux           sync.Mutex
	proxyPaused   bool
	currentConfig *config.Config

	initialQuicDisableGSO, initialQuicDisableGSOExists = os.LookupEnv("QUIC_GO_DISABLE_GSO")
	initialQuicDisableECN, initialQuicDisableECNExists = os.LookupEnv("QUIC_GO_DISABLE_ECN")
)

func readConfig(path string) ([]byte, error) {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return nil, fmt.Errorf("configuration file %s is empty", path)
	}

	return data, err
}

// Parse config with default config path
func Parse() (*config.Config, error) {
	return ParseWithPath(C.Path.Config())
}

// ParseWithPath parse config with custom config path
func ParseWithPath(path string) (*config.Config, error) {
	buf, err := readConfig(path)
	if err != nil {
		return nil, err
	}

	return ParseWithBytes(buf)
}

// ParseWithBytes config with buffer
func ParseWithBytes(buf []byte) (*config.Config, error) {
	return config.Parse(buf)
}

// ParseWithBytesAndService config with buffer and local-owned service config.
func ParseWithBytesAndService(buf []byte, svc *config.ServiceConfig) (*config.Config, error) {
	return config.ParseWithService(buf, svc)
}

// ApplyConfig dispatch configure to all parts without ExternalController
func ApplyConfig(cfg *config.Config, force bool) error {
	mux.Lock()
	defer mux.Unlock()
	before := currentConfig
	previous := proxyStatusLocked()
	previousDNS := resolver.Current()
	if before != nil && !force && !proxyPaused {
		// Non-forced reloads intentionally retain the active built-in ports.
		tun := cfg.General.Tun
		applyPausedGeneral(cfg.General, before.General)
		cfg.General.Tun = tun
		cfg.General.AllowLan, cfg.General.BindAddress = before.General.AllowLan, before.General.BindAddress
		cfg.General.SkipAuthPrefixes = before.General.SkipAuthPrefixes
		cfg.General.LanAllowedIPs, cfg.General.LanDisAllowedIPs = before.General.LanAllowedIPs, before.General.LanDisAllowedIPs
	}
	proxystate.SetPaused(proxyPaused)
	tunnel.OnSuspend()
	// Keep the previous providers alive until all required binds succeed.
	// Initial startup can still expose the controller for repairs.
	stageNetworkLocked(cfg, force, nil)
	if before != nil && !proxyPaused {
		if err := newListenerFailure(previous, proxyStatusLocked()); err != nil {
			stageNetworkLocked(before, true, &previousDNS)
			closeReplacedProviders(cfg.Providers, before.Providers)
			closeReplacedProviders(cfg.RuleProviders, before.RuleProviders)
			tunnel.OnRunning()
			if rollback := newListenerFailure(previous, proxyStatusLocked()); rollback != nil {
				return fmt.Errorf("%w (restore listeners: %v)", err, rollback)
			}
			return err
		}
	}
	tunnel.UpdateRouting(cfg.Proxies, cfg.Providers, cfg.Rules, cfg.SubRules, cfg.RuleProviders)
	if before != nil {
		closeReplacedProviders(before.Providers, cfg.Providers)
		closeReplacedProviders(before.RuleProviders, cfg.RuleProviders)
	}
	updateSniffer(cfg.Sniffer)
	if proxyPaused {
		stopNTP()
	} else {
		updateNTP(cfg.NTP) // initialize NTP after DNS because an NTP server may be a hostname.
	}
	if !proxyPaused {
		updateIPTables(cfg)
	}

	tunnel.OnInnerLoading()

	initInnerTcp()
	loadProvider(cfg.Providers, false)
	updateProfile(cfg)
	loadProvider(cfg.RuleProviders, false)
	runtime.GC()
	if proxyPaused {
		tunnel.OnSuspend()
	} else {
		tunnel.OnRunning()
	}
	updateUpdater(cfg)

	resolver.ResetConnection()
	return nil
}

func stageNetworkLocked(cfg *config.Config, force bool, restoreDNS *resolver.Runtime) {
	log.SetLevel(cfg.General.LogLevel)
	ca.ResetCertificate()
	for _, c := range cfg.TLS.CustomTrustCert {
		if err := ca.AddCertificate(c); err != nil {
			log.Warnln("%s\nadd error: %s", c, err.Error())
		}
	}

	updateExperimental(cfg.Experimental)
	updateUsers(cfg.Users)
	updateHosts(cfg.Hosts)
	geodata.SetOptions(cfg.GeoOptions())

	currentConfig = cfg
	updateGeneral(cfg.General)
	if restoreDNS == nil {
		updateDNS(cfg.DNS, cfg.General.IPv6)
	} else {
		// Preserve the original resolver caches and fake-IP mapping on rollback.
		resolver.SetUseSystemHosts(cfg.DNS.UseSystemHosts)
		resolver.Install(*restoreDNS)
		if cfg.DNS.Enable {
			startDNSListeners(cfg.DNS)
		} else {
			dns.ReCreateServer("", nil, nil)
		}
	}
	updateListeners(cfg.General, cfg.Listeners, force)
	if !proxyPaused {
		updateTun(cfg.General)
		updateTunnels(cfg.Tunnels)
	}
}

func initInnerTcp() {
	inner.New(tunnel.Tunnel)
}

// NetworkState reads live listeners and DNS under the same lock as resume
// and pause so health polling cannot observe a partially rebuilt listener.
func NetworkState() (paused bool, ports *listener.Ports, tun LC.Tun, dnsRunning bool) {
	mux.Lock()
	defer mux.Unlock()
	dnsRunning = !proxyPaused && resolver.Current().DefaultResolver != nil
	if addr := dnsListenAddress(); dnsRunning && addr != "" {
		tcp, udp := dns.ListenerStatus(addr)
		dnsRunning = tcp && udp
	}
	return proxyPaused, listener.GetPorts(), listener.GetTunConf(), dnsRunning
}

// A DNS resolver can run without exposing a listening socket.
func dnsListenAddress() string {
	if currentConfig == nil || currentConfig.DNS == nil || !currentConfig.DNS.Enable {
		return ""
	}
	addr := currentConfig.DNS.Listen
	if _, port, err := net.SplitHostPort(addr); err == nil && (port == "0" || port == "") {
		return ""
	}
	return addr
}

func GetGeneral() *config.General {
	mux.Lock()
	defer mux.Unlock()
	general := getGeneralRuntime()
	if currentConfig != nil && currentConfig.General != nil && (proxyPaused || len(proxyStatusLocked().Failed) > 0) {
		applyPausedGeneral(general, currentConfig.General)
	}
	return general
}

func getGeneralRuntime() *config.General {
	ports := listener.GetPorts()
	// These listener accessors expose internal JSON. The form and the
	// constructors need the original connection URLs on a round trip.
	if currentConfig != nil && currentConfig.General != nil {
		ports.ShadowSocksConfig = currentConfig.General.ShadowSocksConfig
		ports.VmessConfig = currentConfig.General.VmessConfig
	}
	var authenticator []string
	if auth := authStore.Default.Authenticator(); auth != nil {
		authenticator = auth.Users()
	}

	general := &config.General{
		Inbound: config.Inbound{
			Port:              ports.Port,
			SocksPort:         ports.SocksPort,
			RedirPort:         ports.RedirPort,
			TProxyPort:        ports.TProxyPort,
			MixedPort:         ports.MixedPort,
			Tun:               listener.GetTunConf(),
			TuicServer:        listener.GetTuicConf(),
			ShadowSocksConfig: ports.ShadowSocksConfig,
			VmessConfig:       ports.VmessConfig,
			Authentication:    authenticator,
			SkipAuthPrefixes:  inbound.SkipAuthPrefixes(),
			LanAllowedIPs:     inbound.AllowedIPs(),
			LanDisAllowedIPs:  inbound.DisAllowedIPs(),
			AllowLan:          listener.AllowLan(),
			BindAddress:       listener.BindAddress(),
			InboundTfo:        inbound.Tfo(),
			InboundMPTCP:      inbound.MPTCP(),
		},
		Mode:         tunnel.Mode(),
		UnifiedDelay: adapter.UnifiedDelay.Load(),
		LogLevel:     log.Level(),
		IPv6:         !resolver.Current().DisableIPv6,
		Interface:    dialer.DefaultInterface.Load(),
		RoutingMark:  int(dialer.DefaultRoutingMark.Load()),
		GeoXUrl: config.GeoXUrl{
			GeoIp:   geodata.GeoIpUrl(),
			Mmdb:    geodata.MmdbUrl(),
			ASN:     geodata.ASNUrl(),
			GeoSite: geodata.GeoSiteUrl(),
		},
		GeoAutoUpdate:     updater.GeoAutoUpdate(),
		GeoUpdateInterval: updater.GeoUpdateInterval(),
		GeodataMode:       geodata.GeodataMode(),
		GeodataLoader:     geodata.LoaderName(),
		GeositeMatcher:    geodata.SiteMatcherName(),
		TCPConcurrent:     dialer.GetTcpConcurrent(),
		FindProcessMode:   tunnel.FindProcessMode(),
		Sniffing:          tunnel.IsSniffing(),
		GlobalUA:          mihomoHttp.UA(),
		ETagSupport:       resource.ETag(),
		KeepAliveInterval: int(keepalive.KeepAliveInterval() / time.Second),
		KeepAliveIdle:     int(keepalive.KeepAliveIdle() / time.Second),
		DisableKeepAlive:  keepalive.DisableKeepAlive(),
	}

	return general
}

func applyListenerSettings(general *config.General) {
	if listener.AllowLan() != general.AllowLan {
		listener.SetAllowLan(general.AllowLan)
	}
	if !slices.Equal(inbound.SkipAuthPrefixes(), general.SkipAuthPrefixes) {
		inbound.SetSkipAuthPrefixes(general.SkipAuthPrefixes)
	}
	if !slices.Equal(inbound.AllowedIPs(), general.LanAllowedIPs) {
		inbound.SetAllowedIPs(general.LanAllowedIPs)
	}
	if !slices.Equal(inbound.DisAllowedIPs(), general.LanDisAllowedIPs) {
		inbound.SetDisAllowedIPs(general.LanDisAllowedIPs)
	}
	if listener.BindAddress() != general.BindAddress {
		listener.SetBindAddress(general.BindAddress)
	}
}

func updateListeners(general *config.General, listeners map[string]C.InboundListener, force bool) {
	if !proxyPaused {
		listener.PatchInboundListeners(listeners, tunnel.Tunnel, true)
	}
	if !force && !proxyPaused {
		return
	}

	applyListenerSettings(general)
	if proxyPaused {
		return
	}

	recreateListeners(general)
}

// Release ports being reassigned before binding any of them. Otherwise a
// move from e.g. SOCKS to HTTP depends on which protocol is started first.
func recreateListeners(general *config.General) {
	old := listener.GetPorts()
	if old.Port != 0 && old.Port != general.Port {
		listener.ReCreateHTTP(0, tunnel.Tunnel)
	}
	if old.SocksPort != 0 && old.SocksPort != general.SocksPort {
		listener.ReCreateSocks(0, tunnel.Tunnel)
	}
	if old.RedirPort != 0 && old.RedirPort != general.RedirPort {
		listener.ReCreateRedir(0, tunnel.Tunnel)
	}
	if old.TProxyPort != 0 && old.TProxyPort != general.TProxyPort {
		listener.ReCreateTProxy(0, tunnel.Tunnel)
	}
	if old.MixedPort != 0 && old.MixedPort != general.MixedPort {
		listener.ReCreateMixed(0, tunnel.Tunnel)
	}
	if old.ShadowSocksConfig != "" && general.ShadowSocksConfig == "" {
		listener.ReCreateShadowSocks("", tunnel.Tunnel)
	}
	if old.VmessConfig != "" && general.VmessConfig == "" {
		listener.ReCreateVmess("", tunnel.Tunnel)
	}
	listener.ReCreateHTTP(general.Port, tunnel.Tunnel)
	listener.ReCreateSocks(general.SocksPort, tunnel.Tunnel)
	listener.ReCreateRedir(general.RedirPort, tunnel.Tunnel)
	listener.ReCreateTProxy(general.TProxyPort, tunnel.Tunnel)
	listener.ReCreateMixed(general.MixedPort, tunnel.Tunnel)
	listener.ReCreateShadowSocks(general.ShadowSocksConfig, tunnel.Tunnel)
	listener.ReCreateVmess(general.VmessConfig, tunnel.Tunnel)
	listener.ReCreateTuic(general.TuicServer, tunnel.Tunnel)
}

func updateTun(general *config.General) {
	listener.ReCreateTun(general.Tun, tunnel.Tunnel)
}

func updateExperimental(c *config.Experimental) {
	setQuicBoolEnv("QUIC_GO_DISABLE_GSO", c.QUICGoDisableGSO, initialQuicDisableGSO, initialQuicDisableGSOExists)
	setQuicBoolEnv("QUIC_GO_DISABLE_ECN", c.QUICGoDisableECN, initialQuicDisableECN, initialQuicDisableECNExists)
	resolver.SetIP4PEnable(c.IP4PEnable)
}

func setQuicBoolEnv(key string, enabled bool, initialValue string, initialExists bool) {
	if enabled {
		_ = os.Setenv(key, strconv.FormatBool(true))
		return
	}
	if initialExists {
		_ = os.Setenv(key, initialValue)
		return
	}
	_ = os.Unsetenv(key)
}

func updateNTP(c *config.NTP) {
	if c.Enable {
		ntp.ReCreateNTPService(
			net.JoinHostPort(c.Server, strconv.Itoa(c.Port)),
			time.Duration(c.Interval),
			c.DialerProxy,
			tunnel.Tunnel,
			c.WriteToSystem,
		)
	} else {
		stopNTP()
	}
}

func stopNTP() {
	ntp.ReCreateNTPService("", 0, "", nil, false)
}

func updateDNS(c *config.DNS, generalIPv6 bool) {
	if !c.Enable {
		resolver.Install(resolver.Runtime{DisableIPv6: !generalIPv6})
		dns.ReCreateServer("", nil, nil)
		return
	}

	ipv6 := c.IPv6 && generalIPv6
	r := dns.NewResolver(dns.Config{
		Main:                 c.NameServer,
		Fallback:             c.Fallback,
		IPv6:                 ipv6,
		IPv6Timeout:          c.IPv6Timeout,
		FallbackIPFilter:     c.FallbackIPFilter,
		FallbackDomainFilter: c.FallbackDomainFilter,
		FallbackLazyQuery:    c.FallbackLazyQuery,
		Default:              c.DefaultNameserver,
		Policy:               c.NameServerPolicy,
		ProxyServer:          c.ProxyServerNameserver,
		ProxyServerPolicy:    c.ProxyServerPolicy,
		DirectServer:         c.DirectNameServer,
		DirectFollowPolicy:   c.DirectFollowPolicy,
		CacheAlgorithm:       c.CacheAlgorithm,
		CacheMaxSize:         c.CacheMaxSize,
	})
	m := dns.NewEnhancer(dns.EnhancerConfig{
		IPv6:                 ipv6,
		EnhancedMode:         c.EnhancedMode,
		FakeIPPool:           c.FakeIPPool,
		FakeIPPool6:          c.FakeIPPool6,
		FakeIPSkipper:        c.FakeIPSkipper,
		FakeIPTTL:            c.FakeIPTTL,
		UseHosts:             c.UseHosts,
		FakeIPDisableMapping: c.FakeIPDisableMapping,
	})

	// reuse cache of old host mapper
	if old, ok := resolver.Current().DefaultHostMapper.(*dns.ResolverEnhancer); ok {
		m.PatchFrom(old)
	}
	state := resolver.Runtime{
		DefaultResolver: r, DefaultService: dns.NewService(r, m), DefaultHostMapper: m,
		ProxyServerHostResolver: r.Resolver, DirectHostResolver: r.Resolver, DisableIPv6: !generalIPv6,
	}
	if r.ProxyResolver.Invalid() {
		state.ProxyServerHostResolver = r.ProxyResolver
	}
	if r.DirectResolver.Invalid() {
		state.DirectHostResolver = r.DirectResolver
	}
	resolver.SetUseSystemHosts(c.UseSystemHosts)
	resolver.Install(state)

	if proxyPaused {
		dns.ReCreateServer("", nil, nil)
		return
	}

	startDNSListeners(c)
}

func startDNSListeners(c *config.DNS) {
	lc := inbound.NewListenConfig()
	lc.SetRouteMark(c.ListenRoutingMark)
	dns.ReCreateServer(c.Listen, lc, resolver.Current().DefaultService)
}

func updateHosts(tree *trie.DomainTrie[resolver.HostValue]) {
	resolver.SetDefaultHosts(resolver.NewHosts(tree))
}

// Workers belonging to a replaced config must not wake up on the next resume.
func closeReplacedProviders[T P.Provider](old, current map[string]T) {
	for name, p := range old {
		if closer, ok := any(p).(interface{ Close() error }); ok && any(current[name]) != any(p) {
			_ = closer.Close()
		}
	}
}

func loadProvider[T P.Provider](providers map[string]T, resuming bool) {
	load := func(pv T) {
		name := pv.Name()
		if resuming {
			if deferred, ok := any(pv).(interface{ ResumeInitial() error }); ok {
				if err := deferred.ResumeInitial(); err != nil {
					log.Errorln("resume provider %s error: %v", name, err)
				}
			}
			return
		}
		if pv.VehicleType() == P.Compatible {
			log.Infoln("Start initial compatible provider %s", name)
		} else {
			log.Infoln("Start initial provider %s", name)
		}

		if err := pv.Initial(); err != nil {
			switch pv.Type() {
			case P.Proxy:
				{
					log.Errorln("initial proxy provider %s error: %v", name, err)
				}
			case P.Rule:
				{
					log.Errorln("initial rule provider %s error: %v", name, err)
				}
			}
		}
	}

	wg := sync.WaitGroup{}
	ch := make(chan struct{}, concurrentCount)
	for _, pv := range providers {
		pv := pv
		wg.Add(1)
		ch <- struct{}{}
		go func() {
			defer func() { <-ch; wg.Done() }()
			load(pv)
		}()
	}
	wg.Wait()
}

func buildRuntimeSnifferConfig(snifferConfig *sniffer.Config) *sniffer.Config {
	effective := &sniffer.Config{}
	if snifferConfig != nil {
		*effective = *snifferConfig
	}
	// Keep the dispatcher ready to sniff so the runtime API switch can enable
	// it even when the YAML has no sniffer section or enable: false.
	effective.Enable = true
	if len(effective.Sniffers) == 0 {
		effective.Sniffers = map[snifferTypes.Type]sniffer.SnifferConfig{
			snifferTypes.TLS:  {OverrideDest: true},
			snifferTypes.HTTP: {OverrideDest: true},
			snifferTypes.QUIC: {OverrideDest: true},
		}
		hasPolicy := effective.ForceDnsMapping || effective.ParsePureIp ||
			len(effective.ForceDomain) > 0 || len(effective.SkipSrcAddress) > 0 ||
			len(effective.SkipDstAddress) > 0 || len(effective.SkipDomain) > 0
		if !hasPolicy {
			effective.ForceDnsMapping = true
			effective.ParsePureIp = true
		}
	}
	return effective
}

func updateSniffer(snifferConfig *sniffer.Config) {
	enabled := snifferConfig != nil && snifferConfig.Enable
	dispatcher, err := sniffer.NewDispatcher(buildRuntimeSnifferConfig(snifferConfig))
	if err != nil {
		log.Warnln("initial sniffer failed, err:%v", err)
		tunnel.UpdateSniffer(dispatcher)
		tunnel.SetSniffing(false)
		return
	}

	tunnel.UpdateSniffer(dispatcher)
	tunnel.SetSniffing(enabled)

	if enabled {
		log.Infoln("Sniffer is loaded and working")
	} else {
		log.Infoln("Sniffer is closed")
	}
}

func updateTunnels(tunnels []LC.Tunnel) {
	listener.PatchTunnel(tunnels, tunnel.Tunnel)
}

func updateUpdater(cfg *config.Config) {
	general := cfg.General
	updater.SetGeoAutoUpdate(general.GeoAutoUpdate)
	updater.SetGeoUpdateInterval(general.GeoUpdateInterval)
	updater.RegisterGeoUpdater()

	controller := cfg.Controller
	updater.DefaultUiUpdater = updater.NewUiUpdater(controller.ExternalUI, controller.ExternalUIURL, controller.ExternalUIName)
	if !proxyPaused {
		updater.DefaultUiUpdater.AutoDownloadUI()
	}
}

func updateGeneral(general *config.General) {
	tunnel.SetMode(general.Mode)
	tunnel.SetFindProcessMode(general.FindProcessMode)

	dialer.SetTcpConcurrent(general.TCPConcurrent)
	if general.TCPConcurrent {
		log.Infoln("Use tcp concurrent")
	}

	inbound.SetTfo(general.InboundTfo)
	inbound.SetMPTCP(general.InboundMPTCP)

	keepalive.SetKeepAliveIdle(time.Duration(general.KeepAliveIdle) * time.Second)
	keepalive.SetKeepAliveInterval(time.Duration(general.KeepAliveInterval) * time.Second)
	keepalive.SetDisableKeepAlive(general.DisableKeepAlive)

	adapter.UnifiedDelay.Store(general.UnifiedDelay)

	dialer.DefaultInterface.Store(general.Interface)
	dialer.DefaultRoutingMark.Store(int32(general.RoutingMark))
	if general.RoutingMark > 0 {
		log.Infoln("Use routing mark: %#x", general.RoutingMark)
	}

	iface.FlushCache()

	mihomoHttp.SetUA(general.GlobalUA)
	resource.SetETag(general.ETagSupport)
}

func updateUsers(users []auth.AuthUser) {
	authenticator := auth.NewAuthenticator(users)
	authStore.Default.SetAuthenticator(authenticator)
	if authenticator != nil {
		log.Infoln("Authentication of local server updated")
	}
}

func updateProfile(cfg *config.Config) {
	profileCfg := cfg.Profile

	profile.StoreSelected.Store(profileCfg.StoreSelected)
	if profileCfg.StoreSelected {
		patchSelectGroup(cfg.Proxies)
	}
}

func patchSelectGroup(proxies map[string]C.Proxy) {
	mapping := cachefile.Cache().SelectedMap()
	if mapping == nil {
		return
	}

	for name, outbound := range proxies {
		selector, ok := outbound.Adapter().(outboundgroup.SelectAble)
		if !ok {
			continue
		}

		selected, exist := mapping[name]
		if !exist {
			continue
		}

		selector.ForceSet(selected)
	}
}

func updateIPTables(cfg *config.Config) {
	tproxy.CleanupTProxyIPTables()

	iptables := cfg.IPTables
	if runtime.GOOS != "linux" || !iptables.Enable {
		return
	}

	var err error
	defer func() {
		if err != nil {
			log.Errorln("[IPTABLES] setting iptables failed: %s", err.Error())
		}
	}()

	if cfg.General.Tun.Enable {
		err = fmt.Errorf("when tun is enabled, iptables cannot be set automatically")
		return
	}

	var (
		inboundInterface = "lo"
		bypass           = iptables.Bypass
		tProxyPort       = cfg.General.TProxyPort
		dnsCfg           = cfg.DNS
		DnsRedirect      = iptables.DnsRedirect

		dnsPort netip.AddrPort
	)

	if tProxyPort == 0 {
		err = fmt.Errorf("tproxy-port must be greater than zero")
		return
	}

	if DnsRedirect {
		if !dnsCfg.Enable {
			err = fmt.Errorf("DNS server must be enable")
			return
		}

		dnsPort, err = netip.ParseAddrPort(dnsCfg.Listen)
		if err != nil {
			err = fmt.Errorf("DNS server must be correct")
			return
		}
	}

	if iptables.InboundInterface != "" {
		inboundInterface = iptables.InboundInterface
	}

	dialer.DefaultRoutingMark.CompareAndSwap(0, 2158)

	err = tproxy.SetTProxyIPTables(inboundInterface, bypass, uint16(tProxyPort), DnsRedirect, dnsPort.Port())
	if err != nil {
		return
	}

	log.Infoln("[IPTABLES] Setting iptables completed")
}

func Shutdown() {
	listener.Cleanup()
	tproxy.CleanupTProxyIPTables()
	resolver.StoreFakePoolState()

	log.Warnln("Mihomo shutting down")
}
