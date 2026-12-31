package config

import (
	"strings"
	"testing"

	"github.com/metacubex/mihomo/component/resolver"
	"github.com/metacubex/mihomo/component/trie"
)

func TestRejectSelfReferencingHosts(t *testing.T) {
	for _, entries := range []string{
		"alias.test: alias.test", "ALIAS.test: alias.TEST.", "'*.alias.test': a.alias.test",
		"one.test: two.test\n  two.test: three.test\n  three.test: one.test",
	} {
		if _, err := Parse([]byte("hosts:\n  " + entries + "\nrules: ['MATCH,DIRECT']\n")); err == nil || !strings.Contains(err.Error(), "cycle") {
			t.Errorf("expected cycle for %q, got %v", entries, err)
		}
	}
	cfg, err := Parse([]byte("hosts:\n  alias.test: next.test\n  next.test: final.test\n  final.test: 192.0.2.10\n"))
	if err != nil {
		t.Fatal(err)
	}
	h := resolver.NewHosts(cfg.Hosts)
	if v, ok := h.Search("alias.test", false); !ok || len(v.IPs) != 1 || v.IPs[0].String() != "192.0.2.10" {
		t.Fatalf("valid chain: %+v", v)
	}
}

func TestHostsGuardUnvalidatedTree(t *testing.T) {
	tree := trie.New[resolver.HostValue]()
	if err := tree.Insert("alias.test", resolver.HostValue{IsDomain: true, Domain: "alias.test"}); err != nil {
		t.Fatal(err)
	}
	h := resolver.NewHosts(tree)
	if _, ok := h.Search("alias.test", false); ok {
		t.Fatal("cycle resolved")
	}
}
