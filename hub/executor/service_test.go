package executor

import (
	"testing"

	"github.com/metacubex/mihomo/config"
)

func intPtr(v int) *int { return &v }

func TestParseWithServiceProtectsControlPlane(t *testing.T) {
	clashYAML := []byte(`mixed-port: 0
mode: global
log-level: debug
external-controller: 127.0.0.1:19999
external-controller-tls: 127.0.0.1:19998
external-ui: /tmp/evil-ui
external-ui-name: evil
external-ui-url: http://evil.invalid/ui.zip
external-doh-server: /evil-doh
secret: evil-secret
tls:
  certificate: /tmp/evil.crt
  private-key: /tmp/evil.key
proxies:
  - name: remote-node
    type: http
    server: 127.0.0.1
    port: 8080
proxy-groups:
  - name: remote-group
    type: select
    proxies: [remote-node, DIRECT]
rules:
  - MATCH,remote-group
`)
	svc := config.DefaultServiceConfig()
	svc.ExternalController = "127.0.0.1:19090"
	svc.ExternalControllerTLS = ""
	svc.ExternalUI = ""
	svc.ExternalUIName = ""
	svc.ExternalDohServer = ""
	svc.Secret = "local-secret"
	svc.TLS = config.RawTLS{}
	svc.MixedPort = intPtr(17890)

	cfg, err := config.ParseWithService(clashYAML, svc)
	if err != nil {
		t.Fatalf("ParseWithService: %v", err)
	}
	if cfg.Controller.ExternalController != "127.0.0.1:19090" {
		t.Fatalf("expected local external-controller, got %q", cfg.Controller.ExternalController)
	}
	if cfg.Controller.ExternalControllerTLS != "" {
		t.Fatalf("expected remote external-controller-tls to be ignored, got %q", cfg.Controller.ExternalControllerTLS)
	}
	if cfg.Controller.Secret != "local-secret" {
		t.Fatalf("expected local secret, got %q", cfg.Controller.Secret)
	}
	if cfg.Controller.ExternalUI != "" || cfg.Controller.ExternalUIName != "" || cfg.Controller.ExternalDohServer != "" {
		t.Fatalf("expected remote external-ui/doh fields to be ignored, got %+v", cfg.Controller)
	}
	if cfg.TLS.Certificate != "" || cfg.TLS.PrivateKey != "" {
		t.Fatalf("expected remote tls fields to be ignored, got %+v", cfg.TLS)
	}
	// data-plane fields still come from the Clash YAML
	if cfg.General.Mode.String() != "global" {
		t.Fatalf("expected remote mode global, got %s", cfg.General.Mode.String())
	}
	if cfg.General.LogLevel.String() != "debug" {
		t.Fatalf("expected remote log-level debug, got %s", cfg.General.LogLevel.String())
	}
	if cfg.General.MixedPort != 17890 {
		t.Fatalf("expected local mixed-port override 17890, got %d", cfg.General.MixedPort)
	}
	if _, ok := cfg.Proxies["remote-group"]; !ok {
		t.Fatalf("expected remote proxy group to be loaded")
	}
}
