package net_test

import (
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	N "github.com/metacubex/mihomo/common/net"
)

func TestCloseDuringHandshake(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	started, release := make(chan struct{}), make(chan struct{})
	panics := make(chan any, 1)
	listener := N.NewHandleContextListener(context.Background(), raw, func(ctx context.Context, conn net.Conn) (net.Conn, error) {
		close(started)
		<-release
		return conn, nil
	}, func(v any) { panics <- v })
	accepted := make(chan error, 1)
	go func() {
		_, err := listener.Accept()
		accepted <- err
	}()
	peer, err := net.DialTimeout("tcp", listener.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("handshake did not start")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-accepted:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatalf("unexpected accept error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Accept did not unblock")
	}
	close(release)
	_ = peer.SetReadDeadline(time.Now().Add(2 * time.Second))
	if _, err := peer.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("late connection was not closed: %v", err)
	}
	select {
	case v := <-panics:
		t.Fatalf("late handler panicked: %v", v)
	default:
	}
}

func TestCloseBeforeAccept(t *testing.T) {
	raw, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := N.NewHandleContextListener(context.Background(), raw, nil, nil)
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := listener.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("unexpected accept error: %v", err)
	}
}
