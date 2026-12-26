// Command buildtool builds and packages mihomo for a target platform with the
// web console embedded into the binary.
package main

import (
	"archive/zip"
	"compress/gzip"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const modulePath = "github.com/metacubex/mihomo"

type target struct {
	label  string
	goarch string
	env    []string
}

type options struct {
	targetOS     string
	archs        string
	outDir       string
	version      string
	tags         string
	skipFrontend bool
	buildTime    string
}

func main() {
	var opts options
	flag.StringVar(&opts.targetOS, "os", "", "target platform: darwin (macos), linux, or windows")
	flag.StringVar(&opts.archs, "archs", "", "comma-separated architectures (default: amd64,arm64; supports current, amd64-v1/v2/v3, armv5/v6/v7, etc.)")
	flag.StringVar(&opts.outDir, "out", "dist", "output directory for binaries and archives")
	flag.StringVar(&opts.version, "version", os.Getenv("VERSION"), "version string (default: derived from git)")
	flag.StringVar(&opts.tags, "tags", "with_gvisor", "Go build tags")
	flag.BoolVar(&opts.skipFrontend, "skip-frontend", false, "skip building the web frontend and use existing embedded assets")
	flag.Parse()

	if err := run(opts); err != nil {
		fmt.Fprintf(os.Stderr, "\nbuild failed: %v\n", err)
		os.Exit(1)
	}
}

func run(opts options) error {
	goos, err := normalizeOS(opts.targetOS)
	if err != nil {
		return err
	}
	root, err := findRepoRoot()
	if err != nil {
		return err
	}
	opts.targetOS = goos
	if opts.outDir == "" {
		opts.outDir = "dist"
	}
	if !filepath.IsAbs(opts.outDir) {
		opts.outDir = filepath.Join(root, opts.outDir)
	}
	if err := os.MkdirAll(opts.outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	targets, err := parseTargets(opts.archs, goos)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("no build targets selected")
	}

	if opts.version == "" {
		opts.version = defaultVersion(root)
	}
	opts.version = sanitizeVersion(opts.version)
	if opts.buildTime == "" {
		opts.buildTime = time.Now().UTC().Format(time.RFC3339)
	}

	if opts.skipFrontend {
		fmt.Println("==> Skipping frontend build (--skip-frontend)")
	} else {
		fmt.Println("==> Building web frontend")
		if err := buildFrontend(root); err != nil {
			return err
		}
	}
	if _, err := os.Stat(filepath.Join(root, "hub", "route", "webui", "dist", "index.html")); err != nil {
		return fmt.Errorf("embedded frontend assets not found at hub/route/webui/dist/index.html (run without --skip-frontend or build web/ first): %w", err)
	}

	fmt.Printf("==> Building mihomo %s targets for %s (version %s)\n", opts.targetOS, targetsDescription(targets), opts.version)
	for _, tgt := range targets {
		binaryName := fmt.Sprintf("mihomo-%s-%s", opts.targetOS, tgt.label)
		if opts.targetOS == "windows" {
			binaryName += ".exe"
		}
		binaryPath := filepath.Join(opts.outDir, binaryName)

		fmt.Printf("\n==> [%s/%s] go build -> %s\n", opts.targetOS, tgt.label, binaryPath)
		if err := buildBackend(root, opts, tgt, binaryPath); err != nil {
			return err
		}

		var archivePath string
		if opts.targetOS == "windows" {
			archivePath = filepath.Join(opts.outDir, fmt.Sprintf("%s-%s.zip", strings.TrimSuffix(binaryName, ".exe"), opts.version))
			fmt.Printf("==> [%s/%s] zip -> %s\n", opts.targetOS, tgt.label, archivePath)
			if err := packageZip(binaryPath, archivePath); err != nil {
				return err
			}
		} else {
			archivePath = filepath.Join(opts.outDir, fmt.Sprintf("%s-%s.gz", binaryName, opts.version))
			fmt.Printf("==> [%s/%s] gzip -> %s\n", opts.targetOS, tgt.label, archivePath)
			if err := packageGzip(binaryPath, archivePath); err != nil {
				return err
			}
		}
		fmt.Printf("==> [%s/%s] done: %s + %s\n", opts.targetOS, tgt.label, filepath.Base(binaryPath), filepath.Base(archivePath))
	}

	fmt.Printf("\nAll done. Output directory: %s\n", opts.outDir)
	return nil
}

func normalizeOS(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "darwin", "mac", "macos", "osx":
		return "darwin", nil
	case "linux":
		return "linux", nil
	case "windows", "win":
		return "windows", nil
	case "":
		return "", errors.New("missing --os value (darwin, linux, or windows)")
	default:
		return "", fmt.Errorf("unsupported target OS %q (use darwin, linux, or windows)", value)
	}
}

func findRepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		data, readErr := os.ReadFile(filepath.Join(dir, "go.mod"))
		if readErr == nil && strings.Contains(string(data), "module "+modulePath) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("could not locate mihomo repository root (go.mod not found)")
		}
		dir = parent
	}
}

func parseTargets(spec, goos string) ([]target, error) {
	if strings.TrimSpace(spec) == "" {
		spec = "amd64,arm64"
	}
	var targets []target
	seen := map[string]bool{}
	for _, raw := range strings.Split(spec, ",") {
		item := strings.ToLower(strings.TrimSpace(raw))
		if item == "" {
			continue
		}
		if item == "current" {
			item = runtime.GOARCH
		}
		var tgt target
		switch {
		case item == "amd64":
			tgt = target{label: "amd64", goarch: "amd64"}
		case item == "amd64-v1" || item == "amd64-v2" || item == "amd64-v3":
			v := strings.TrimPrefix(item, "amd64-")
			tgt = target{label: item, goarch: "amd64", env: []string{"GOAMD64=" + v}}
		case item == "arm64":
			tgt = target{label: "arm64", goarch: "arm64"}
		case item == "386":
			tgt = target{label: "386", goarch: "386"}
		case item == "arm":
			tgt = target{label: "arm", goarch: "arm", env: []string{"GOARM=7"}}
		case item == "armv5" || item == "armv6" || item == "armv7":
			tgt = target{label: item, goarch: "arm", env: []string{"GOARM=" + strings.TrimPrefix(item, "armv")}}
		case item == "riscv64" || item == "loong64" || item == "ppc64le" || item == "s390x" ||
			item == "mips" || item == "mipsle" || item == "mips64" || item == "mips64le":
			tgt = target{label: item, goarch: item}
		case item == "mips-softfloat":
			tgt = target{label: item, goarch: "mips", env: []string{"GOMIPS=softfloat"}}
		case item == "mips-hardfloat":
			tgt = target{label: item, goarch: "mips", env: []string{"GOMIPS=hardfloat"}}
		case item == "mipsle-softfloat":
			tgt = target{label: item, goarch: "mipsle", env: []string{"GOMIPS=softfloat"}}
		case item == "mipsle-hardfloat":
			tgt = target{label: item, goarch: "mipsle", env: []string{"GOMIPS=hardfloat"}}
		default:
			return nil, fmt.Errorf("unsupported architecture %q for %s", raw, goos)
		}
		if !seen[tgt.label] {
			seen[tgt.label] = true
			targets = append(targets, tgt)
		}
	}
	return targets, nil
}

func targetsDescription(targets []target) string {
	labels := make([]string, 0, len(targets))
	for _, tgt := range targets {
		labels = append(labels, tgt.label)
	}
	return strings.Join(labels, ",")
}

func defaultVersion(root string) string {
	if out, err := gitOutput(root, "describe", "--tags", "--always", "--dirty"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	if out, err := gitOutput(root, "rev-parse", "--short", "HEAD"); err == nil && strings.TrimSpace(out) != "" {
		return strings.TrimSpace(out)
	}
	return "unknown"
}

func gitOutput(root string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return string(out), nil
}

func sanitizeVersion(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range version {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '_', r == '+':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

func buildFrontend(root string) error {
	if _, err := exec.LookPath("pnpm"); err != nil {
		return fmt.Errorf("pnpm not found in PATH; install Node.js and pnpm to build the embedded web console: %w", err)
	}
	webDir := filepath.Join(root, "web")
	if err := runPnpm(webDir, "install", "--frozen-lockfile"); err != nil {
		return fmt.Errorf("pnpm install failed: %w", err)
	}
	if err := runPnpm(webDir, "build"); err != nil {
		return fmt.Errorf("pnpm build failed: %w", err)
	}
	return nil
}

func runPnpm(dir string, args ...string) error {
	if runtime.GOOS == "windows" {
		// pnpm is usually installed as pnpm.cmd on Windows.
		cmdArgs := append([]string{"/d", "/s", "/c", "pnpm"}, args...)
		return runCommand(dir, nil, "cmd.exe", cmdArgs...)
	}
	return runCommand(dir, nil, "pnpm", args...)
}

func buildBackend(root string, opts options, tgt target, outputPath string) error {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return fmt.Errorf("go not found in PATH: %w", err)
	}
	ldflags := fmt.Sprintf(
		"-X %s/constant.Version=%s -X %s/constant.BuildTime=%s -w -s -buildid=",
		modulePath, opts.version, modulePath, opts.buildTime,
	)
	args := []string{"build"}
	if strings.TrimSpace(opts.tags) != "" {
		args = append(args, "-tags", opts.tags)
	}
	args = append(args, "-trimpath", "-ldflags", ldflags, "-o", outputPath, ".")
	env := []string{
		"CGO_ENABLED=0",
		"GOOS=" + opts.targetOS,
		"GOARCH=" + tgt.goarch,
	}
	env = append(env, tgt.env...)
	return runCommand(root, env, goBin, args...)
}

func runCommand(dir string, env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if err := cmd.Run(); err != nil {
		return err
	}
	return nil
}

func packageGzip(binaryPath, archivePath string) error {
	in, err := os.Open(binaryPath)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}

	out, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	zw.Name = filepath.Base(binaryPath)
	zw.ModTime = info.ModTime()
	if _, err := io.Copy(zw, in); err != nil {
		zw.Close()
		out.Close()
		_ = os.Remove(archivePath)
		return err
	}
	if err := zw.Close(); err != nil {
		out.Close()
		_ = os.Remove(archivePath)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(archivePath)
		return err
	}
	return os.Chmod(archivePath, 0o644)
}

func packageZip(binaryPath, archivePath string) error {
	out, err := os.Create(archivePath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(out)
	info, err := os.Stat(binaryPath)
	if err != nil {
		zw.Close()
		out.Close()
		_ = os.Remove(archivePath)
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		zw.Close()
		out.Close()
		_ = os.Remove(archivePath)
		return err
	}
	header.Name = filepath.Base(binaryPath)
	header.Method = zip.Deflate
	w, err := zw.CreateHeader(header)
	if err != nil {
		zw.Close()
		out.Close()
		_ = os.Remove(archivePath)
		return err
	}
	in, err := os.Open(binaryPath)
	if err != nil {
		zw.Close()
		out.Close()
		_ = os.Remove(archivePath)
		return err
	}
	_, copyErr := io.Copy(w, in)
	in.Close()
	closeErr := zw.Close()
	outErr := out.Close()
	if copyErr != nil || closeErr != nil || outErr != nil {
		_ = os.Remove(archivePath)
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return outErr
	}
	return nil
}
