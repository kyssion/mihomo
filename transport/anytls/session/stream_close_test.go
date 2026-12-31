package session

import (
	"net"
	"testing"
)

func TestConcurrentStreamClose(t *testing.T) {
	for i := 0; i < 100; i++ {
		stream := newStream(1, &Session{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = stream.Write(nil)
			_, _ = stream.Read(make([]byte, 1))
		}()
		stream.closeLocally()
		<-done
		if _, err := stream.Write(nil); err != net.ErrClosed {
			t.Fatal("write after close:", err)
		}
		if _, err := stream.Read(make([]byte, 1)); err != net.ErrClosed {
			t.Fatal("read after close:", err)
		}
	}
}
