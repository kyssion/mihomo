package route

import (
	"fmt"
	"strings"
	"testing"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
	"github.com/metacubex/mihomo/config"
)

func TestConcurrentServiceEdits(t *testing.T) {
	m := setupPhase5Manager(t, phase5RouteYAML)
	for i := 0; i < 8; i++ {
		start := make(chan struct{})
		results := make(chan int, 3)
		for _, body := range []string{
			fmt.Sprintf(`{"apply":false,"global-ua":"agent%d"}`, i),
			fmt.Sprintf(`{"apply":false,"keep-alive-idle":%d}`, 30+i),
			fmt.Sprintf(`{"external-ui-name":"ui%d"}`, i),
		} {
			go func(body string) {
				method, handler := http.MethodPatch, patchServiceConfigOverrides
				if strings.Contains(body, "external-ui-name") {
					method, handler = http.MethodPut, updateServiceConfig
				}
				req := httptest.NewRequest(method, "/service", strings.NewReader(body))
				rec := httptest.NewRecorder()
				<-start
				handler(rec, req)
				results <- rec.Code
			}(body)
		}
		close(start)
		for j := 0; j < 3; j++ {
			if code := <-results; code != 200 {
				t.Errorf("save status %d", code)
			}
		}
		svc, err := config.LoadServiceConfig(m.ServicePath())
		if err != nil {
			t.Fatal(err)
		}
		for _, current := range []*config.ServiceConfig{svc, m.Service()} {
			if current.GlobalUA == nil || *current.GlobalUA != fmt.Sprintf("agent%d", i) ||
				current.KeepAliveIdle == nil || *current.KeepAliveIdle != 30+i ||
				current.ExternalUIName != fmt.Sprintf("ui%d", i) {
				t.Fatalf("lost independent edit in round %d", i)
			}
		}
	}
}
