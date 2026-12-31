package hub

import (
	"github.com/metacubex/mihomo/config"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/hub/route"
	"github.com/metacubex/mihomo/log"
)

type Option func(*config.Config)

func WithExternalUI(externalUI string) Option {
	return func(cfg *config.Config) {
		cfg.Controller.ExternalUI = externalUI
	}
}

func WithExternalController(externalController string) Option {
	return func(cfg *config.Config) {
		cfg.Controller.ExternalController = externalController
	}
}

func WithExternalControllerTLS(externalControllerTLS string) Option {
	return func(cfg *config.Config) {
		cfg.Controller.ExternalControllerTLS = externalControllerTLS
	}
}

func WithExternalControllerUnix(externalControllerUnix string) Option {
	return func(cfg *config.Config) {
		cfg.Controller.ExternalControllerUnix = externalControllerUnix
	}
}

func WithExternalControllerPipe(externalControllerPipe string) Option {
	return func(cfg *config.Config) {
		cfg.Controller.ExternalControllerPipe = externalControllerPipe
	}
}

func WithExternalControllerRoutingMark(externalControllerRoutingMark int) Option {
	return func(cfg *config.Config) {
		cfg.Controller.ExternalControllerRoutingMark = externalControllerRoutingMark
	}
}

func WithSecret(secret string) Option {
	return func(cfg *config.Config) {
		cfg.Controller.Secret = secret
	}
}

// ApplyConfig dispatch configure to all parts include ExternalController
func ApplyConfig(cfg *config.Config) error {
	if err := executor.ApplyConfig(cfg, true); err != nil {
		return err
	}
	applyRoute(cfg)
	route.ResetRuleWindowStats()
	return nil
}

func applyRoute(cfg *config.Config) {
	route.SetUIPath(cfg.Controller.ExternalUI)
	route.ReCreateServer(&route.Config{
		Addr:           cfg.Controller.ExternalController,
		TLSAddr:        cfg.Controller.ExternalControllerTLS,
		UnixAddr:       cfg.Controller.ExternalControllerUnix,
		PipeAddr:       cfg.Controller.ExternalControllerPipe,
		RoutingMark:    cfg.Controller.ExternalControllerRoutingMark,
		Secret:         cfg.Controller.Secret,
		Certificate:    cfg.TLS.Certificate,
		PrivateKey:     cfg.TLS.PrivateKey,
		ClientAuthType: cfg.TLS.ClientAuthType,
		ClientAuthCert: cfg.TLS.ClientAuthCert,
		EchKey:         cfg.TLS.EchKey,
		DohServer:      cfg.Controller.ExternalDohServer,
		IsDebug:        cfg.General.LogLevel == log.DEBUG,
		Cors: route.Cors{
			AllowOrigins:        cfg.Controller.Cors.AllowOrigins,
			AllowPrivateNetwork: cfg.Controller.Cors.AllowPrivateNetwork,
		},
	})
}

// Parse call at the beginning of mihomo
func Parse(configBytes []byte, options ...Option) error {
	var cfg *config.Config
	var err error

	if len(configBytes) != 0 {
		cfg, err = executor.ParseWithBytes(configBytes)
	} else {
		cfg, err = executor.Parse()
	}

	if err != nil {
		return err
	}

	for _, option := range options {
		option(cfg)
	}

	return ApplyConfig(cfg)
}

// ParseWithService parses Clash YAML bytes with the local service config
// overlaid, applies CLI overrides and dispatches the full config, including the
// external controller.
func ParseWithService(configBytes []byte, svc *config.ServiceConfig, options ...Option) error {
	cfg, err := executor.ParseWithBytesAndService(configBytes, svc)
	if err != nil {
		return err
	}
	for _, option := range options {
		option(cfg)
	}
	return ApplyConfig(cfg)
}

// ApplyRuntimeWithService parses and applies a Clash YAML config without
// recreating the external controller HTTP server. Used when refreshing a
// config source at runtime.
func ApplyRuntimeWithService(configBytes []byte, svc *config.ServiceConfig, options ...Option) error {
	cfg, err := executor.ParseWithBytesAndService(configBytes, svc)
	if err != nil {
		return err
	}
	for _, option := range options {
		option(cfg)
	}
	if err := executor.ApplyConfig(cfg, true); err != nil {
		return err
	}
	route.ResetRuleWindowStats()
	return nil
}
