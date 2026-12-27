package fakeip

import (
	"net/netip"
	"testing"
)

func TestPoolCloneFromSelfDoesNotDeadlock(t *testing.T) {
	pool, err := New(Options{IPNet: netip.MustParsePrefix("198.18.0.0/16")})
	if err != nil {
		t.Fatal(err)
	}
	pool.CloneFrom(pool)
	pool6, err := New(Options{IPNet: netip.MustParsePrefix("fc00::/120")})
	if err != nil {
		t.Fatal(err)
	}
	pool.CloneFrom(pool6)
}
