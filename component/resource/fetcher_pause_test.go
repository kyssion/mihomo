package resource

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/component/proxystate"
)

type pauseVehicle struct {
	*HTTPVehicle
	reads   atomic.Int32
	started chan struct{}
	stopped chan struct{}
}

func (v *pauseVehicle) Read(ctx context.Context, _ utils.HashType) ([]byte, utils.HashType, error) {
	if v.reads.Add(1) == 2 && v.started != nil {
		close(v.started)
		<-ctx.Done()
		close(v.stopped)
		return nil, utils.HashType{}, ctx.Err()
	}
	data := []byte("example")
	return data, utils.MakeHash(data), nil
}

func pauseFetcher(t *testing.T, interval time.Duration) (*pauseVehicle, *Fetcher[string]) {
	t.Helper()
	proxystate.SetPaused(true)
	t.Cleanup(func() { proxystate.SetPaused(false) })
	v := &pauseVehicle{HTTPVehicle: NewHTTPVehicle("http://localhost/", filepath.Join(t.TempDir(), "provider.yaml"), "", nil, time.Second, 0)}
	f := NewFetcher("demo", interval, v, nil, func(b []byte) (string, error) { return string(b), nil }, nil)
	t.Cleanup(func() { _ = f.Close() })
	return v, f
}

func TestPausedProviderDefersInitialDownload(t *testing.T) {
	v, f := pauseFetcher(t, 0)
	if _, err := f.Initial(); err != nil || v.reads.Load() != 0 {
		t.Fatal("paused startup fetched remote", err)
	}
	for i := 0; i < 2; i++ {
		if err := f.ResumeInitial(); err != nil {
			t.Fatal(err)
		}
	}
	proxystate.SetPaused(false)
	if f.UpdatedAt().IsZero() || v.reads.Load() != 1 {
		t.Fatal("provider without auto refresh missed resume")
	}
}

func TestPauseCancelsAutomaticProviderRead(t *testing.T) {
	v, f := pauseFetcher(t, 20*time.Millisecond)
	v.started, v.stopped = make(chan struct{}), make(chan struct{})
	if _, err := f.Initial(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.Update(); err != nil || v.reads.Load() != 1 {
		t.Fatal("explicit update blocked", err)
	}
	if err := f.ResumeInitial(); err != nil {
		t.Fatal(err)
	}
	proxystate.SetPaused(false)
	select {
	case <-v.started:
	case <-time.After(2 * time.Second):
		t.Fatal("no periodic read")
	}
	proxystate.SetPaused(true)
	select {
	case <-v.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight download not cancelled")
	}
	time.Sleep(60 * time.Millisecond)
	if v.reads.Load() != 2 || f.Status().LastError != "" {
		t.Fatal("paused worker fetched or recorded failure")
	}
	if _, _, err := f.Update(); err != nil || v.reads.Load() != 3 {
		t.Fatal("explicit update unavailable", err)
	}
}
