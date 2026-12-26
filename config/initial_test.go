package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	C "github.com/metacubex/mihomo/constant"
)

func TestInitCreatesDefaultConfigInNewDirectory(t *testing.T) {
	oldHome := C.Path.HomeDir()
	oldConfig := C.Path.Config()
	defer func() {
		C.SetHomeDir(oldHome)
		C.SetConfig(oldConfig)
	}()

	home := filepath.Join(t.TempDir(), C.DefaultConfigDirName)
	configPath := filepath.Join(home, "clash-config.yaml")
	C.SetHomeDir(home)
	C.SetConfig(configPath)

	if err := Init(home); err != nil {
		t.Fatalf("Init: %v", err)
	}

	if _, err := os.Stat(home); err != nil {
		t.Fatalf("stat home: %v", err)
	}
	if runtime.GOOS != "windows" {
		dirInfo, err := os.Stat(home)
		if err != nil {
			t.Fatalf("stat home: %v", err)
		}
		if dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("expected home dir permission 0700, got %o", dirInfo.Mode().Perm())
		}
		info, err := os.Stat(configPath)
		if err != nil {
			t.Fatalf("stat default config: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("expected config permission 0600, got %o", info.Mode().Perm())
		}
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != defaultConfigContent {
		t.Fatalf("unexpected default config content:\n%s", data)
	}
	raw, err := UnmarshalRawConfig(data)
	if err != nil {
		t.Fatalf("default config is invalid: %v", err)
	}
	if raw.MixedPort != 7890 || raw.ExternalController != "127.0.0.1:9090" {
		t.Fatalf("unexpected default config values: mixed-port=%d controller=%q", raw.MixedPort, raw.ExternalController)
	}
	if len(raw.Rule) != 1 || !strings.EqualFold(raw.Rule[0], "MATCH,DIRECT") {
		t.Fatalf("unexpected default rules: %v", raw.Rule)
	}
}

func TestInitKeepsExistingConfig(t *testing.T) {
	oldHome := C.Path.HomeDir()
	oldConfig := C.Path.Config()
	defer func() {
		C.SetHomeDir(oldHome)
		C.SetConfig(oldConfig)
	}()

	home := t.TempDir()
	configPath := filepath.Join(home, "custom.yaml")
	const custom = "mixed-port: 17890\n"
	if err := os.WriteFile(configPath, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	C.SetHomeDir(home)
	C.SetConfig(configPath)

	if err := Init(home); err != nil {
		t.Fatalf("Init: %v", err)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != custom {
		t.Fatalf("existing config was overwritten: %q", data)
	}
}
