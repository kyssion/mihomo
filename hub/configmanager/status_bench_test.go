package configmanager

import (
	"strconv"
	"testing"

	"github.com/metacubex/mihomo/config"
)

func BenchmarkStatus(b *testing.B) {
	for _, sz := range []int{0, 1000} {
		b.Run(strconv.Itoa(sz)+"-hosts", func(b *testing.B) {
			svc := config.DefaultServiceConfig()
			svc.ActiveConfigSource = "local"
			svc.ConfigSources = []config.ConfigSource{{Name: "local", Type: config.ConfigSourceLocal, Path: "clash-config.yaml"}}
			if sz > 0 {
				h := make(map[string]any, sz)
				for i := 0; i < sz; i++ {
					h[strconv.Itoa(i)+".test"] = "127.0.0.1"
				}
				svc.Hosts = &h
			}
			m := &Manager{homeDir: b.TempDir(), service: svc}
			if _, err := cloneServiceConfig(svc); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				m.SourcesStatus()
			}
		})
	}
}
