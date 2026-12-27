package main

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/metacubex/mihomo/hub/configmanager"
	"github.com/metacubex/mihomo/hub/executor"
	"github.com/metacubex/mihomo/log"
)

// startDesktopParentWatchdog exits the sidecar kernel if the desktop shell
// process that launched it disappears unexpectedly (for example on SIGKILL,
// force quit or a crash). Normal desktop quit stops the sidecar directly.
func startDesktopParentWatchdog(manager *configmanager.Manager) {
	raw := strings.TrimSpace(os.Getenv("MIHOMO_DESKTOP_PARENT_PID"))
	if raw == "" {
		return
	}
	parentPID, err := strconv.Atoi(raw)
	if err != nil || parentPID <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if processAlive(parentPID) {
				continue
			}
			log.Warnln("[Desktop] parent process %d exited, shutting down sidecar kernel", parentPID)
			if manager != nil {
				manager.Stop()
			}
			executor.Shutdown()
			os.Exit(0)
		}
	}()
}
