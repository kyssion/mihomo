package route

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/mihomo/adapter/inbound"
	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/component/ca"
	"github.com/metacubex/mihomo/component/ech"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/route/webui"
	"github.com/metacubex/mihomo/log"
	"github.com/metacubex/mihomo/ntp"
	"github.com/metacubex/mihomo/tunnel/statistic"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/cors"
	"github.com/metacubex/chi/middleware"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/tls"
)

var (
	uiPath = ""

	serverApplyMu sync.Mutex
	httpServer    *http.Server
	tlsServer     *http.Server
	unixServer    *http.Server
	pipeServer    *http.Server

	embedMode = false

	runtimeSecretHolder = &secretHolder{}
)

type secretHolder struct {
	mu          sync.RWMutex
	secret      string
	authEnabled bool
}

func (h *secretHolder) Get() string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.secret
}

func (h *secretHolder) Set(secret string) {
	h.mu.Lock()
	h.secret = secret
	h.mu.Unlock()
}

func (h *secretHolder) EnableAuth() {
	h.mu.Lock()
	h.authEnabled = true
	h.mu.Unlock()
}

func (h *secretHolder) DisableAuth() {
	h.mu.Lock()
	h.authEnabled = false
	h.mu.Unlock()
}

func (h *secretHolder) AuthEnabled() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.authEnabled
}

func setRuntimeSecret(secret string) {
	runtimeSecretHolder.Set(secret)
}

func SetEmbedMode(embed bool) {
	embedMode = embed
}

type Traffic struct {
	Up        int64 `json:"up"`
	Down      int64 `json:"down"`
	UpTotal   int64 `json:"upTotal"`
	DownTotal int64 `json:"downTotal"`
}

type Memory struct {
	Inuse   uint64 `json:"inuse"`
	OSLimit uint64 `json:"oslimit"` // maybe we need it in the future
}

type Config struct {
	Addr           string
	TLSAddr        string
	UnixAddr       string
	PipeAddr       string
	RoutingMark    int
	Secret         string
	Certificate    string
	PrivateKey     string
	ClientAuthType string
	ClientAuthCert string
	EchKey         string
	DohServer      string
	IsDebug        bool
	Cors           Cors
}

type Cors struct {
	AllowOrigins        []string
	AllowPrivateNetwork bool
}

func (c Cors) Apply(r chi.Router) {
	r.Use(cors.New(cors.Options{
		AllowedOrigins:      c.AllowOrigins,
		AllowedMethods:      []string{"GET", "POST", "PUT", "PATCH", "DELETE"},
		AllowedHeaders:      []string{"Content-Type", "Authorization"},
		AllowPrivateNetwork: c.AllowPrivateNetwork,
		MaxAge:              300,
	}).Handler)
}

type runtimeControllerState struct {
	mu       sync.RWMutex
	recorded bool
	addr     string
	tlsAddr  string
	unixAddr string
	pipeAddr string
}

var runtimeController runtimeControllerState

func recordRuntimeController(cfg *Config) {
	if cfg == nil {
		return
	}
	runtimeController.mu.Lock()
	runtimeController.recorded = true
	runtimeController.addr = cfg.Addr
	runtimeController.tlsAddr = cfg.TLSAddr
	runtimeController.unixAddr = cfg.UnixAddr
	runtimeController.pipeAddr = cfg.PipeAddr
	runtimeController.mu.Unlock()
}

func currentRuntimeController() (addr, tlsAddr, unixAddr, pipeAddr string, recorded bool) {
	runtimeController.mu.RLock()
	defer runtimeController.mu.RUnlock()
	return runtimeController.addr, runtimeController.tlsAddr, runtimeController.unixAddr, runtimeController.pipeAddr, runtimeController.recorded
}

func ReCreateServer(cfg *Config) {
	recordRuntimeController(cfg)
	go start(cfg)
	go startTLS(cfg)
	go startUnix(cfg)
	if inbound.SupportNamedPipe {
		go startPipe(cfg)
	}
}

func SetUIPath(path string) {
	if path == "" {
		uiPath = ""
		return
	}
	uiPath = C.Path.Resolve(path)
}

func router(isDebug bool, secret string, dohServer string, cors Cors) *chi.Mux {
	return buildRouter(isDebug, secret, dohServer, cors, true)
}

func buildRouter(isDebug bool, secret string, dohServer string, cors Cors, manageAuth bool) *chi.Mux {
	startOverviewBackgroundTasks()
	r := chi.NewRouter()
	cors.Apply(r)
	r.Group(func(r chi.Router) {
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.Body != nil {
					req.Body = http.MaxBytesReader(w, req.Body, 32<<20)
				}
				next.ServeHTTP(w, req)
			})
		})
		if manageAuth {
			runtimeSecretHolder.Set(secret)
			if secret != "" {
				runtimeSecretHolder.EnableAuth()
				r.Use(authentication(runtimeSecretHolder))
			} else {
				runtimeSecretHolder.DisableAuth()
			}
		} else if secret != "" {
			runtimeSecretHolder.Set(secret)
			runtimeSecretHolder.EnableAuth()
			r.Use(authentication(runtimeSecretHolder))
		}
		r.Mount("/debug", func() http.Handler {
			debugRouter := chi.NewRouter()
			debugRouter.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if log.Level() != log.DEBUG {
						http.NotFound(w, r)
						return
					}
					next.ServeHTTP(w, r)
				})
			})
			debugRouter.Put("/gc", func(w http.ResponseWriter, r *http.Request) {
				debug.FreeOSMemory()
			})
			handler := middleware.Profiler
			debugRouter.Mount("/", handler())
			return debugRouter
		}())
		r.Get("/", hello)
		r.Get("/logs", getLogs)
		r.Get("/traffic", traffic)
		r.Get("/traffic/history", getTrafficHistory)
		r.Get("/memory", memory)
		r.Get("/version", version)
		r.Get("/overview/top", getTopStats)
		r.Get("/audit", getAuditLog)
		r.Mount("/diagnostics", diagnosticsRouter())
		r.Mount("/configs", configRouter())
		r.Mount("/service", serviceRouter())
		r.Mount("/config-sources", configSourceRouter())
		r.Mount("/backups", backupRouter())
		r.Mount("/proxies", proxyRouter())
		r.Mount("/group", groupRouter())
		r.Mount("/rules", ruleRouter())
		r.Mount("/connections", connectionRouter())
		r.Mount("/providers/proxies", proxyProviderRouter())
		r.Mount("/providers/rules", ruleProviderRouter())
		r.Mount("/cache", cacheRouter())
		r.Mount("/dns", dnsRouter())
		r.Mount("/storage", storageRouter())
		if !embedMode { // disallow restart in embed mode
			r.Mount("/restart", restartRouter())
		}
		r.Mount("/upgrade", upgradeRouter())
		addExternalRouters(r)

	})

	if uiPath != "" {
		r.Group(func(r chi.Router) {
			fs := http.StripPrefix("/ui", http.FileServer(http.Dir(uiPath)))
			r.Get("/ui", http.RedirectHandler("/ui/", http.StatusTemporaryRedirect).ServeHTTP)
			r.Get("/ui/*", func(w http.ResponseWriter, r *http.Request) {
				fs.ServeHTTP(w, r)
			})
		})
	} else if embeddedUI, err := webui.FS(); err == nil {
		r.Group(func(r chi.Router) {
			fs := http.StripPrefix("/ui", http.FileServer(http.FS(embeddedUI)))
			r.Get("/ui", http.RedirectHandler("/ui/", http.StatusTemporaryRedirect).ServeHTTP)
			r.Get("/ui/*", func(w http.ResponseWriter, r *http.Request) {
				fs.ServeHTTP(w, r)
			})
		})
	}
	if len(dohServer) > 0 && dohServer[0] == '/' {
		r.Mount(dohServer, dohRouter())
	}

	return r
}

func start(cfg *Config) {
	serverApplyMu.Lock()
	if httpServer != nil {
		_ = httpServer.Close()
		httpServer = nil
	}
	if len(cfg.Addr) == 0 {
		serverApplyMu.Unlock()
		return
	}
	lc := inbound.NewListenConfig()
	lc.SetRouteMark(cfg.RoutingMark)
	l, err := lc.Listen(context.Background(), "tcp", cfg.Addr)
	if err != nil {
		serverApplyMu.Unlock()
		log.Errorln("External controller listen error: %s", err)
		return
	}
	log.Infoln("RESTful API listening at: %s", l.Addr().String())
	server := &http.Server{Handler: router(cfg.IsDebug, cfg.Secret, cfg.DohServer, cfg.Cors)}
	httpServer = server
	serverApplyMu.Unlock()
	if err = server.Serve(l); err != nil {
		log.Errorln("External controller serve error: %s", err)
	}
}

func startTLS(cfg *Config) {
	serverApplyMu.Lock()
	if tlsServer != nil {
		_ = tlsServer.Close()
		tlsServer = nil
	}
	if len(cfg.TLSAddr) == 0 {
		serverApplyMu.Unlock()
		return
	}
	certLoader, err := ca.NewTLSKeyPairLoader(cfg.Certificate, cfg.PrivateKey)
	if err != nil {
		serverApplyMu.Unlock()
		log.Errorln("External controller tls listen error: %s", err)
		return
	}
	lc := inbound.NewListenConfig()
	lc.SetRouteMark(cfg.RoutingMark)
	l, err := lc.Listen(context.Background(), "tcp", cfg.TLSAddr)
	if err != nil {
		serverApplyMu.Unlock()
		log.Errorln("External controller tls listen error: %s", err)
		return
	}
	log.Infoln("RESTful API tls listening at: %s", l.Addr().String())
	tlsConfig := &tls.Config{Time: ntp.Now}
	tlsConfig.NextProtos = []string{"h2", "http/1.1"}
	tlsConfig.GetCertificate = func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		return certLoader()
	}
	tlsConfig.ClientAuth = ca.ClientAuthTypeFromString(cfg.ClientAuthType)
	if len(cfg.ClientAuthCert) > 0 {
		if tlsConfig.ClientAuth == tls.NoClientCert {
			tlsConfig.ClientAuth = tls.RequireAndVerifyClientCert
		}
	}
	if tlsConfig.ClientAuth == tls.VerifyClientCertIfGiven || tlsConfig.ClientAuth == tls.RequireAndVerifyClientCert {
		pool, err := ca.LoadCertificates(cfg.ClientAuthCert)
		if err != nil {
			_ = l.Close()
			serverApplyMu.Unlock()
			log.Errorln("External controller tls listen error: %s", err)
			return
		}
		tlsConfig.ClientCAs = pool
	}
	if cfg.EchKey != "" {
		if err := ech.LoadECHKey(cfg.EchKey, tlsConfig); err != nil {
			_ = l.Close()
			serverApplyMu.Unlock()
			log.Errorln("External controller tls serve error: %s", err)
			return
		}
	}
	server := &http.Server{Handler: router(cfg.IsDebug, cfg.Secret, cfg.DohServer, cfg.Cors)}
	tlsServer = server
	serverApplyMu.Unlock()
	if err = server.Serve(tls.NewListener(l, tlsConfig)); err != nil {
		log.Errorln("External controller tls serve error: %s", err)
	}
}

func startUnix(cfg *Config) {
	serverApplyMu.Lock()
	if unixServer != nil {
		_ = unixServer.Close()
		unixServer = nil
	}
	if len(cfg.UnixAddr) == 0 {
		serverApplyMu.Unlock()
		return
	}
	{
		addr := C.Path.Resolve(cfg.UnixAddr)

		dir := filepath.Dir(addr)
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				serverApplyMu.Unlock()
				log.Errorln("External controller unix listen error: %s", err)
				return
			}
		}

		// https://devblogs.microsoft.com/commandline/af_unix-comes-to-windows/
		//
		// Note: As mentioned above in the ‘security’ section, when a socket binds a socket to a valid pathname address,
		// a socket file is created within the filesystem. On Linux, the application is expected to unlink
		// (see the notes section in the man page for AF_UNIX) before any other socket can be bound to the same address.
		// The same applies to Windows unix sockets, except that, DeleteFile (or any other file delete API)
		// should be used to delete the socket file prior to calling bind with the same path.
		if info, statErr := os.Lstat(addr); statErr == nil {
			if info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeSocket == 0 {
				serverApplyMu.Unlock()
				log.Errorln("External controller unix listen error: refusing to remove non-socket path %s", addr)
				return
			}
			if removeErr := os.Remove(addr); removeErr != nil {
				serverApplyMu.Unlock()
				log.Errorln("External controller unix listen error: remove stale socket %s: %s", addr, removeErr)
				return
			}
		} else if !os.IsNotExist(statErr) {
			serverApplyMu.Unlock()
			log.Errorln("External controller unix listen error: inspect %s: %s", addr, statErr)
			return
		}

		lc := inbound.NewListenConfig()
		lc.SetRouteMark(0) // don't set route mark for unix socket
		l, err := lc.Listen(context.Background(), "unix", addr)
		if err != nil {
			serverApplyMu.Unlock()
			log.Errorln("External controller unix listen error: %s", err)
			return
		}
		if chmodErr := os.Chmod(addr, 0o600); chmodErr != nil {
			log.Warnln("External controller unix chmod error: %s", chmodErr)
		}
		log.Infoln("RESTful API unix listening at: %s", l.Addr().String())

		server := &http.Server{
			Handler: buildRouter(cfg.IsDebug, cfg.Secret, cfg.DohServer, cfg.Cors, true),
		}
		unixServer = server
		serverApplyMu.Unlock()
		if err = server.Serve(l); err != nil {
			log.Errorln("External controller unix serve error: %s", err)
		}
	}
}

func startPipe(cfg *Config) {
	serverApplyMu.Lock()
	if pipeServer != nil {
		_ = pipeServer.Close()
		pipeServer = nil
	}
	if len(cfg.PipeAddr) == 0 {
		serverApplyMu.Unlock()
		return
	}
	{
		if !strings.HasPrefix(cfg.PipeAddr, "\\\\.\\pipe\\") { // windows namedpipe must start with "\\.\pipe\"
			serverApplyMu.Unlock()
			log.Errorln("External controller pipe listen error: windows namedpipe must start with \"\\\\.\\pipe\\\"")
			return
		}

		l, err := inbound.ListenNamedPipe(cfg.PipeAddr)
		if err != nil {
			serverApplyMu.Unlock()
			log.Errorln("External controller pipe listen error: %s", err)
			return
		}
		log.Infoln("RESTful API pipe listening at: %s", l.Addr().String())

		server := &http.Server{
			Handler: buildRouter(cfg.IsDebug, cfg.Secret, cfg.DohServer, cfg.Cors, true),
		}
		pipeServer = server
		serverApplyMu.Unlock()
		if err = server.Serve(l); err != nil {
			log.Errorln("External controller pipe serve error: %s", err)
		}
	}
}

func safeEqual(a, b string) bool {
	aBuf := utils.ImmutableBytesFromString(a)
	bBuf := utils.ImmutableBytesFromString(b)
	return subtle.ConstantTimeCompare(aBuf, bBuf) == 1
}

func authentication(holder *secretHolder) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		fn := func(w http.ResponseWriter, r *http.Request) {
			secret := holder.Get()
			if secret == "" {
				next.ServeHTTP(w, r)
				return
			}
			// Browser websocket not support custom header
			if r.Header.Get("Upgrade") == "websocket" && r.URL.Query().Get("token") != "" {
				token := r.URL.Query().Get("token")
				if !safeEqual(token, secret) {
					render.Status(r, http.StatusUnauthorized)
					render.JSON(w, r, ErrUnauthorized)
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			header := r.Header.Get("Authorization")
			bearer, token, found := strings.Cut(header, " ")

			hasInvalidHeader := bearer != "Bearer"
			hasInvalidSecret := !found || !safeEqual(token, secret)
			if hasInvalidHeader || hasInvalidSecret {
				render.Status(r, http.StatusUnauthorized)
				render.JSON(w, r, ErrUnauthorized)
				return
			}
			next.ServeHTTP(w, r)
		}
		return http.HandlerFunc(fn)
	}
}

func hello(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, render.M{"hello": "mihomo"})
}

func traffic(w http.ResponseWriter, r *http.Request) {
	wsConn, err := openStream(r, w)
	if err != nil {
		return
	}
	if wsConn != nil {
		defer wsConn.Close()
	}

	if wsConn == nil {
		w.Header().Set("Content-Type", "application/json")
		render.Status(r, http.StatusOK)
	}

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	t := statistic.DefaultManager
	buf := &bytes.Buffer{}
	for {
		select {
		case <-r.Context().Done():
			return
		case <-wsConn.Done():
			return
		case <-tick.C:
		}
		buf.Reset()
		up, down := t.Now()
		upTotal, downTotal := t.Total()
		if err := json.NewEncoder(buf).Encode(Traffic{
			Up:        up,
			Down:      down,
			UpTotal:   upTotal,
			DownTotal: downTotal,
		}); err != nil {
			break
		}

		if wsConn == nil {
			_, err = w.Write(buf.Bytes())
			w.(http.Flusher).Flush()
		} else {
			err = wsConn.writeText(buf.Bytes())
		}

		if err != nil {
			break
		}
	}
}

func memory(w http.ResponseWriter, r *http.Request) {
	wsConn, err := openStream(r, w)
	if err != nil {
		return
	}
	if wsConn != nil {
		defer wsConn.Close()
	}

	if wsConn == nil {
		w.Header().Set("Content-Type", "application/json")
		render.Status(r, http.StatusOK)
	}

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	t := statistic.DefaultManager
	buf := &bytes.Buffer{}
	first := true
	for {
		select {
		case <-r.Context().Done():
			return
		case <-wsConn.Done():
			return
		case <-tick.C:
		}
		buf.Reset()

		inuse := t.Memory()
		// make chat.js begin with zero
		// this is shit var,but we need output 0 for first time
		if first {
			inuse = 0
			first = false
		}
		if err := json.NewEncoder(buf).Encode(Memory{
			Inuse:   inuse,
			OSLimit: 0,
		}); err != nil {
			break
		}
		if wsConn == nil {
			_, err = w.Write(buf.Bytes())
			w.(http.Flusher).Flush()
		} else {
			err = wsConn.writeText(buf.Bytes())
		}

		if err != nil {
			break
		}
	}
}

type Log struct {
	Type    string `json:"type"`
	Payload string `json:"payload"`
}
type LogStructuredField struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}
type LogStructured struct {
	Time    string               `json:"time"`
	Level   string               `json:"level"`
	Message string               `json:"message"`
	Fields  []LogStructuredField `json:"fields"`
}

var structuredLogFieldPattern = regexp.MustCompile(`(?:^|[\s,;，；])([A-Za-z_][A-Za-z0-9_.-]*)=("[^"]*"|'[^']*'|[^\s,;，；]+)`)

func isSensitiveLogFieldKey(key string) bool {
	lower := strings.ToLower(key)
	for _, token := range []string{"secret", "token", "password", "passwd", "api_key", "api-key", "apikey", "private-key", "private_key", "psk", "uuid", "authorization"} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func parseStructuredLogFields(text string) []LogStructuredField {
	matches := structuredLogFieldPattern.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return nil
	}
	fields := make([]LogStructuredField, 0, len(matches))
	for _, match := range matches {
		key := text[match[2]:match[3]]
		if isSensitiveLogFieldKey(key) {
			continue
		}
		// Do not parse query parameters from URLs embedded in log messages.
		prefix := text[:match[2]]
		if last := strings.LastIndexAny(prefix, " \t\r\n"); last >= 0 {
			prefix = prefix[last+1:]
		}
		if strings.Contains(prefix, "://") || strings.ContainsAny(prefix, "?&") {
			continue
		}
		value := text[match[4]:match[5]]
		if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'')) {
			value = value[1 : len(value)-1]
		}
		fields = append(fields, LogStructuredField{Key: key, Value: value})
	}
	return fields
}

func splitStructuredLog(payload string) (string, []LogStructuredField) {
	fields := []LogStructuredField{}
	message := payload
	if strings.HasPrefix(payload, "[") {
		if end := strings.IndexByte(payload, ']'); end > 1 && end <= 40 {
			module := payload[1:end]
			if !strings.ContainsAny(module, "\r\n") {
				rest := strings.TrimSpace(payload[end+1:])
				if rest != "" {
					fields = append(fields, LogStructuredField{Key: "module", Value: module})
					message = rest
				}
			}
		}
	}
	if message != payload || !strings.HasPrefix(payload, "[") {
		fields = append(fields, parseStructuredLogFields(message)...)
	}
	return message, fields
}

func getLogs(w http.ResponseWriter, r *http.Request) {
	levelText := r.URL.Query().Get("level")
	if levelText == "" {
		levelText = "info"
	}

	formatText := r.URL.Query().Get("format")
	isStructured := false
	if formatText == "structured" {
		isStructured = true
	}

	level, ok := log.LogLevelMapping[levelText]
	if !ok {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}

	wsConn, err := openStream(r, w)
	if err != nil {
		return
	}
	if wsConn != nil {
		defer wsConn.Close()
	}

	if wsConn == nil {
		w.Header().Set("Content-Type", "application/json")
		render.Status(r, http.StatusOK)
	}

	ch := make(chan log.Event, 1024)
	sub := log.Subscribe()
	defer log.UnSubscribe(sub)
	buf := &bytes.Buffer{}

	go func() {
		for logM := range sub {
			select {
			case ch <- logM:
			default:
			}
		}
		close(ch)
	}()

	for {
		var logM log.Event
		select {
		case <-r.Context().Done():
			return
		case <-wsConn.Done():
			return
		case event, ok := <-ch:
			if !ok {
				return
			}
			logM = event
		}
		if logM.LogLevel < level {
			continue
		}
		buf.Reset()

		if !isStructured {
			if err := json.NewEncoder(buf).Encode(Log{
				Type:    logM.Type(),
				Payload: logM.Payload,
			}); err != nil {
				break
			}
		} else {
			message, fields := splitStructuredLog(logM.Payload)
			if err := json.NewEncoder(buf).Encode(LogStructured{
				Time:    time.Now().Format(time.TimeOnly),
				Level:   logM.Type(),
				Message: message,
				Fields:  fields,
			}); err != nil {
				break
			}
		}

		var err error
		if wsConn == nil {
			_, err = w.Write(buf.Bytes())
			w.(http.Flusher).Flush()
		} else {
			err = wsConn.writeText(buf.Bytes())
		}

		if err != nil {
			break
		}
	}
}

func buildVersionInfo() render.M {
	return render.M{
		"meta":      C.Meta,
		"version":   C.Version,
		"os":        runtime.GOOS,
		"arch":      runtime.GOARCH,
		"goVersion": runtime.Version(),
		"pid":       os.Getpid(),
		"startedAt": processStartTime.Format(time.RFC3339),
		"uptime":    int64(time.Since(processStartTime).Seconds()),
	}
}

func version(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, buildVersionInfo())
}
