package log

import (
	"testing"
)

func BenchmarkLogHistory(b *testing.B) {
	for i := 0; i < 600; i++ {
		appendHistory(DEBUG, "small")
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		appendHistory(DEBUG, "small")
	}
}
