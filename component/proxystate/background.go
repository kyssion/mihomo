// Package proxystate coordinates automatic network jobs across proxy sessions.
// A tunnel can also be suspended briefly while loading a configuration. That
// does not represent a user pause and must not change this state.
package proxystate

import (
	"context"
	"sync"

	"github.com/metacubex/mihomo/common/contextutils"
)

var (
	mu            sync.Mutex
	session, stop = context.WithCancel(context.Background())
	resume        chan struct{}
)

func SetPaused(paused bool) {
	mu.Lock()
	defer mu.Unlock()
	if paused == (resume != nil) {
		return
	}
	if paused {
		resume = make(chan struct{})
		stop()
	} else {
		session, stop = context.WithCancel(context.Background())
		close(resume)
		resume = nil
	}
}

// Session is cancelled on pause. Explicit management requests use their own
// context and remain available while the proxy is stopped.
func Session() context.Context {
	mu.Lock()
	defer mu.Unlock()
	return session
}

// Wait blocks a worker until the proxy is enabled or its owner is closed.
func Wait(owner context.Context) bool {
	for owner.Err() == nil {
		mu.Lock()
		ch := resume
		mu.Unlock()
		if ch == nil {
			return true
		}
		select {
		case <-ch:
		case <-owner.Done():
			return false
		}
	}
	return false
}

// Job is cancelled on either pause or provider shutdown.
func Job(owner context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(Session())
	unregister := contextutils.AfterFunc(owner, cancel)
	if owner.Err() != nil {
		cancel()
	}
	return ctx, func() { unregister(); cancel() }
}
