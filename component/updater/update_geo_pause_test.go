package updater

import (
	"github.com/metacubex/mihomo/component/proxystate"
	"testing"
)

func TestPauseStopsGeoLoopWithoutChangingPreference(t *testing.T) {
	enabled, interval := GeoAutoUpdate(), GeoUpdateInterval()
	t.Cleanup(func() {
		SetGeoAutoUpdate(enabled)
		SetGeoUpdateInterval(interval)
		proxystate.SetPaused(false)
		RegisterGeoUpdater()
	})
	SetGeoAutoUpdate(true)
	SetGeoUpdateInterval(1)
	for _, paused := range []bool{true, false, true, false, true} {
		proxystate.SetPaused(paused)
		RegisterGeoUpdater()
		geoStateMu.Lock()
		scheduled := geoCancel != nil
		geoStateMu.Unlock()
		if scheduled == paused || !GeoAutoUpdate() {
			t.Fatalf("paused=%v scheduled=%v", paused, scheduled)
		}
	}
}
