package resource

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/metacubex/mihomo/common/utils"
	"github.com/metacubex/mihomo/component/proxystate"
	"github.com/metacubex/mihomo/component/slowdown"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/hub/redact"
	"github.com/metacubex/mihomo/log"

	"github.com/metacubex/fswatch"
	"github.com/samber/lo"
)

type Parser[V any] func([]byte) (V, error)
type BundleFile func() (fs.File, error)

// FetcherStatus exposes the latest fetch/update status of a Fetcher.
type FetcherStatus struct {
	LastError     string     `json:"lastError,omitempty"`
	LastErrorAt   *time.Time `json:"lastErrorAt,omitempty"`
	LastSuccessAt *time.Time `json:"lastSuccessAt,omitempty"`
}

type Fetcher[V any] struct {
	ctx             context.Context
	ctxCancel       context.CancelFunc
	resourceType    string
	name            string
	vehicle         P.Vehicle
	bundleFile      BundleFile
	updatedAt       time.Time
	hash            utils.HashType
	parser          Parser[V]
	interval        time.Duration
	onUpdate        func(V)
	watcher         *fswatch.Watcher
	deferredInitial bool // owned by the executor during initialization/resume
	loadBufMutex    sync.Mutex
	statusMutex     sync.RWMutex
	lastError       string
	lastErrorAt     time.Time
	lastSuccessAt   time.Time
	backoff         slowdown.Backoff
}

func (f *Fetcher[V]) Status() FetcherStatus {
	f.statusMutex.RLock()
	defer f.statusMutex.RUnlock()
	status := FetcherStatus{LastError: f.lastError}
	if !f.lastErrorAt.IsZero() {
		t := f.lastErrorAt
		status.LastErrorAt = &t
	}
	if !f.lastSuccessAt.IsZero() {
		t := f.lastSuccessAt
		status.LastSuccessAt = &t
	}
	return status
}

func sanitizeProviderError(err error) error {
	if err == nil {
		return nil
	}
	message := redact.Text(err.Error())
	if message == err.Error() {
		return err
	}
	return errors.New(message)
}

func (f *Fetcher[V]) setStatusError(err error) {
	if err == nil {
		return
	}
	err = sanitizeProviderError(err)
	now := time.Now()
	f.statusMutex.Lock()
	f.lastError = err.Error()
	f.lastErrorAt = now
	f.statusMutex.Unlock()
}

func (f *Fetcher[V]) setStatusSuccess(at time.Time) {
	if at.IsZero() {
		at = time.Now()
	}
	f.statusMutex.Lock()
	f.lastError = ""
	f.lastErrorAt = time.Time{}
	f.lastSuccessAt = at
	f.updatedAt = at
	f.statusMutex.Unlock()
}

func (f *Fetcher[V]) setUpdatedAt(at time.Time) {
	f.statusMutex.Lock()
	f.updatedAt = at
	f.statusMutex.Unlock()
}

func (f *Fetcher[V]) Name() string {
	return f.name
}

func (f *Fetcher[V]) Vehicle() P.Vehicle {
	return f.vehicle
}

func (f *Fetcher[V]) VehicleType() P.VehicleType {
	return f.vehicle.Type()
}

func (f *Fetcher[V]) UpdatedAt() time.Time {
	f.statusMutex.RLock()
	defer f.statusMutex.RUnlock()
	return f.updatedAt
}

func (f *Fetcher[V]) Initial() (V, error) {
	if stat, fErr := os.Stat(f.vehicle.Path()); fErr == nil {
		// local file exists, use it first
		buf, err := os.ReadFile(f.vehicle.Path())
		modTime := stat.ModTime()
		contents, _, err := f.loadBuf(buf, utils.MakeHash(buf), false)
		f.setUpdatedAt(modTime) // reset updatedAt to file's modTime

		if err == nil {
			err = f.startPullLoop(time.Since(modTime) > f.interval)
			if err != nil {
				return lo.Empty[V](), err
			}
			return contents, nil
		}
	}

	// parse local file error, fallback to bundle file
	if f.bundleFile != nil {
		// bundle file exists, use it first
		if file, fErr := f.bundleFile(); fErr == nil {
			defer file.Close()
			buf, err := io.ReadAll(file)
			var modTime time.Time
			if stat, sErr := file.Stat(); sErr == nil {
				modTime = stat.ModTime()
			}
			contents, _, err := f.loadBuf(buf, utils.MakeHash(buf), true)
			f.setUpdatedAt(modTime) // reset updatedAt to file's modTime

			if err == nil {
				log.Infoln("[Provider] %s extract successful from bundle file", f.Name())
				err = f.startPullLoop(time.Since(modTime) > f.interval)
				if err != nil {
					return lo.Empty[V](), err
				}
				return contents, nil
			}
			log.Warnln("[Provider] %s read bundle file error: %s", f.Name(), err.Error())
		} else {
			log.Warnln("[Provider] %s read bundle file error: %s", f.Name(), fErr.Error())
		}
	}

	// An uncached HTTP provider is initialized by ResumeInitial before
	// the executor opens proxy listeners. Manual updates remain available.
	if f.vehicle.Type() == P.HTTP && proxystate.Session().Err() != nil {
		f.deferredInitial = true
		return lo.Empty[V](), nil
	}

	// parse local file error, fallback to remote
	contents, _, updateErr := f.Update()

	// start the pull loop even if f.Update() failed
	err := f.startPullLoop(false)
	if err != nil {
		return lo.Empty[V](), err
	}

	if updateErr != nil {
		return lo.Empty[V](), updateErr
	}

	return contents, nil
}

// ResumeInitial completes the first download exactly once, including for
// providers with no refresh interval. A manual update may have populated it.
func (f *Fetcher[V]) ResumeInitial() error {
	if !f.deferredInitial {
		return nil
	}
	f.deferredInitial = false
	var err error
	if f.UpdatedAt().IsZero() {
		_, _, err = f.Update()
	}
	if f.interval > 0 {
		go f.pullLoop(false)
	}
	return err
}

func (f *Fetcher[V]) Update() (V, bool, error) {
	return f.update(f.ctx)
}

func (f *Fetcher[V]) update(ctx context.Context) (V, bool, error) {
	if err := ctx.Err(); err != nil {
		return lo.Empty[V](), false, err
	}
	f.loadBufMutex.Lock()
	currentHash := f.hash
	f.loadBufMutex.Unlock()
	buf, hash, err := f.vehicle.Read(ctx, currentHash)
	if ctx.Err() != nil {
		return lo.Empty[V](), false, ctx.Err()
	}
	if err != nil {
		f.backoff.AddAttempt() // add a failed attempt to backoff
		err = sanitizeProviderError(err)
		f.setStatusError(err)
		return lo.Empty[V](), false, err
	}
	return f.loadBuf(buf, hash, f.vehicle.Type() != P.File)
}

func (f *Fetcher[V]) SideUpdate(buf []byte) (V, bool, error) {
	return f.loadBuf(buf, utils.MakeHash(buf), true)
}

func (f *Fetcher[V]) loadBuf(buf []byte, hash utils.HashType, updateFile bool) (V, bool, error) {
	f.loadBufMutex.Lock()
	defer f.loadBufMutex.Unlock()

	now := time.Now()
	if f.hash.Equal(hash) {
		if updateFile {
			_ = os.Chtimes(f.vehicle.Path(), now, now)
		}
		f.backoff.Reset() // no error, reset backoff
		f.setStatusSuccess(now)
		return lo.Empty[V](), true, nil
	}

	if buf == nil { // f.hash has been changed between f.vehicle.Read but should not happen (cause by concurrent)
		return lo.Empty[V](), true, nil
	}

	contents, err := f.parser(buf)
	if err != nil {
		f.backoff.AddAttempt() // add a failed attempt to backoff
		err = sanitizeProviderError(err)
		f.setStatusError(err)
		return lo.Empty[V](), false, err
	}
	f.backoff.Reset() // no error, reset backoff

	if updateFile {
		if err = f.vehicle.Write(buf); err != nil {
			err = sanitizeProviderError(err)
			f.setStatusError(err)
			return lo.Empty[V](), false, err
		}
	}
	f.hash = hash
	f.setStatusSuccess(now)

	if f.onUpdate != nil {
		f.onUpdate(contents)
	}

	return contents, false, nil
}

func (f *Fetcher[V]) Close() error {
	f.ctxCancel()
	if f.watcher != nil {
		_ = f.watcher.Close()
	}
	return nil
}

func (f *Fetcher[V]) pullLoop(forceUpdate bool) {
	if !proxystate.Wait(f.ctx) {
		return
	}
	initialInterval := f.interval - time.Since(f.UpdatedAt())
	if initialInterval > f.interval {
		initialInterval = f.interval
	}

	if forceUpdate && initialInterval <= 0 {
		log.Warnln("[Provider] %s not updated for a long time, force refresh", f.Name())
		f.updateWithLog()
		initialInterval = f.interval
	}
	if attempt := f.backoff.Attempt(); attempt > 0 { // f.Update() was failed, decrease the interval from backoff to achieve fast retry
		if duration := f.backoff.ForAttempt(attempt); duration < initialInterval {
			initialInterval = duration
		}
	}

	timer := time.NewTimer(initialInterval)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
			if !proxystate.Wait(f.ctx) {
				return
			}
			f.updateWithLog()
			interval := f.interval
			if attempt := f.backoff.Attempt(); attempt > 0 { // f.Update() was failed, decrease the interval from backoff to achieve fast retry
				if duration := f.backoff.ForAttempt(attempt); duration < interval {
					interval = duration
				}
			}
			timer.Reset(interval)
		case <-f.ctx.Done():
			return
		}
	}
}

func (f *Fetcher[V]) startPullLoop(forceUpdate bool) (err error) {
	// pull contents automatically
	if f.vehicle.Type() == P.File {
		f.watcher, err = fswatch.NewWatcher(fswatch.Options{
			Path:     []string{f.vehicle.Path()},
			Callback: f.updateCallback,
		})
		if err != nil {
			return err
		}
		err = f.watcher.Start()
		if err != nil {
			return err
		}
	} else if f.interval > 0 {
		go f.pullLoop(forceUpdate)
	}
	return
}

func (f *Fetcher[V]) updateCallback(path string) {
	if proxystate.Wait(f.ctx) {
		f.updateWithLog()
	}
}

func (f *Fetcher[V]) updateWithLog() {
	ctx, cancel := proxystate.Job(f.ctx)
	defer cancel()
	_, same, err := f.update(ctx)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Errorln("[Provider] %s pull error: %s", f.Name(), err.Error())
		return
	}

	if same {
		log.Debugln("[Provider] %s's content doesn't change", f.Name())
		return
	}

	log.Infoln("[Provider] %s's content update", f.Name())
	return
}

func NewFetcher[V any](name string, interval time.Duration, vehicle P.Vehicle, bundleFile BundleFile, parser Parser[V], onUpdate func(V)) *Fetcher[V] {
	ctx, cancel := context.WithCancel(context.Background())
	minBackoff := 10 * time.Second
	if interval < minBackoff {
		minBackoff = interval
	}
	return &Fetcher[V]{
		ctx:        ctx,
		ctxCancel:  cancel,
		name:       name,
		bundleFile: bundleFile,
		vehicle:    vehicle,
		parser:     parser,
		onUpdate:   onUpdate,
		interval:   interval,
		backoff: slowdown.Backoff{
			Factor: 2,
			Jitter: false,
			Min:    minBackoff,
			Max:    interval,
		},
	}
}
