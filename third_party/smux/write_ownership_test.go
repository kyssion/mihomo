package smux

import (
	"testing"
	"time"
)

func TestTimeoutReleasesCallerBuffer(t *testing.T) {
	s := &Session{shaper: make(chan writeRequest), die: make(chan struct{})}
	deadline := make(chan time.Time)
	done := make(chan error, 1)
	payload := []byte("original")
	go func() {
		_, err := s.writeFrameInternal(Frame{data: payload}, deadline, CLSDATA)
		done <- err
	}()
	req := <-s.shaper
	close(deadline)
	if err := <-done; err != ErrTimeout {
		t.Fatal(err)
	}
	copy(payload, "modified")
	if string(req.frame.data) != "original" {
		t.Fatal("queued data aliases caller after timeout")
	}
}
