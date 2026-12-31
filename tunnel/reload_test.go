package tunnel

import (
	"context"
	"testing"

	C "github.com/metacubex/mihomo/constant"
)

func TestConcurrentRoutingReload(t *testing.T) {
	defer UpdateRouting(Proxies(), Providers(), Rules(), SubRules(), RuleProviders())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			UpdateProxies(map[string]C.Proxy{}, nil)
			UpdateRules(nil, nil, nil)
		}
	}()
	for i := 0; i < 500; i++ {
		_ = len(Proxies())
		_ = len(Providers())
		_ = len(RuleProviders())
		resolveMetadata(context.Background(), &C.Metadata{SpecialProxy: "test"})
	}
	<-done
}
