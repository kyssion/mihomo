package resolver

import (
	"net/netip"
	"testing"

	"github.com/metacubex/mihomo/component/trie"
)

func TestHostsReloadDuringAliasLookup(t *testing.T) {
	defer SetDefaultHosts(DefaultHosts)
	defer SetUseSystemHosts(UseSystemHosts)

	ip := netip.MustParseAddr("192.0.2.1")
	build := func(target string) Hosts {
		tree := trie.New[HostValue]()
		if err := tree.Insert("alias.test", HostValue{IsDomain: true, Domain: target}); err != nil {
			t.Fatal(err)
		}
		if err := tree.Insert(target, HostValue{IPs: []netip.Addr{ip}}); err != nil {
			t.Fatal(err)
		}
		return NewHosts(tree)
	}
	trees := [2]Hosts{build("one.test"), build("two.test")}
	SetDefaultHosts(trees[0])
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 1000; i++ {
			SetDefaultHosts(trees[i%2])
			SetUseSystemHosts(i%2 == 0)
		}
	}()
	for i := 0; i < 1000; i++ {
		got, ok := DefaultHosts.Search("alias.test", false)
		if !ok || len(got.IPs) != 1 || got.IPs[0] != ip {
			t.Errorf("inconsistent alias lookup during reload: %v", got)
			break
		}
	}
	<-done
}
