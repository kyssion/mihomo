package route

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/metacubex/mihomo/tunnel/statistic"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
)

func TestBuildTrafficHistoryRangeAndAggregation(t *testing.T) {
	trafficHistoryMu.Lock()
	trafficHistoryNext = 0
	trafficHistoryCount = 0
	now := time.Now().Unix()
	trafficHistoryRing[0] = trafficSample{time: now - 2, up: 100, down: 200}
	trafficHistoryRing[1] = trafficSample{time: now - 1, up: 300, down: 400}
	trafficHistoryNext = 2
	trafficHistoryCount = 2
	trafficHistoryMu.Unlock()
	t.Cleanup(func() {
		trafficHistoryMu.Lock()
		trafficHistoryNext = 0
		trafficHistoryCount = 0
		trafficHistoryMu.Unlock()
	})

	history := buildTrafficHistory(60)
	if history.Range != 60 || history.BucketSeconds != 1 || len(history.Points) != 60 {
		t.Fatalf("unexpected history shape: %+v", history)
	}
	var upTotal, downTotal int64
	for _, point := range history.Points {
		upTotal += point.Up
		downTotal += point.Down
	}
	if upTotal < 300 || upTotal > 400 || downTotal < 400 || downTotal > 600 {
		t.Fatalf("unexpected aggregated traffic totals up=%d down=%d", upTotal, downTotal)
	}

	longRange := buildTrafficHistory(3600)
	if longRange.BucketSeconds != 30 || len(longRange.Points) != 120 {
		t.Fatalf("unexpected 1h history shape: %+v", longRange)
	}
}

func TestGetTrafficHistoryValidation(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/traffic/history?range=bad", nil)
	rec := httptest.NewRecorder()
	getTrafficHistory(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid range, got %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/traffic/history?range=60", nil)
	rec = httptest.NewRecorder()
	getTrafficHistory(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload TrafficHistoryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Range != 60 || len(payload.Points) != 60 {
		t.Fatalf("unexpected payload: %+v", payload)
	}
}

func TestRuleWindowTracker(t *testing.T) {
	tracker := &ruleWindowTracker{stats: map[string]*ruleWindowStat{}}
	nowStamp := time.Now().Unix() / ruleWindowBucketSeconds
	stat := &ruleWindowStat{initialized: true}
	add := func(stamp, hits, misses uint64) {
		idx := int(stamp % ruleWindowBucketCount)
		stat.buckets[idx] = ruleWindowBucket{stamp: int64(stamp), hits: hits, misses: misses}
	}
	add(uint64(nowStamp), 3, 4)
	add(uint64(nowStamp-1), 5, 6)
	add(uint64(nowStamp-40), 100, 100)
	tracker.stats["0:key"] = stat

	hits, misses := tracker.windowFor("0:key", 300)
	if hits != 8 || misses != 10 {
		t.Fatalf("expected 300s window to include current buckets only, got hits=%d misses=%d", hits, misses)
	}
	hits, misses = tracker.windowFor("0:key", 0)
	if hits != 0 || misses != 0 {
		t.Fatalf("zero window should return zeros, got %d/%d", hits, misses)
	}
	tracker.reset()
	hits, misses = tracker.windowFor("0:key", 300)
	if hits != 0 || misses != 0 {
		t.Fatalf("reset should clear window buckets, got %d/%d", hits, misses)
	}
}

func TestGetConnectionHistoryHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/connections/history?limit=5", nil)
	rec := httptest.NewRecorder()
	getConnectionHistory(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload struct {
		Connections []statistic.ClosedConnection `json:"connections"`
		Limit       int                          `json:"limit"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Limit != 5 {
		t.Fatalf("unexpected limit: %+v", payload)
	}
}

func TestBuildConfigSummaryAndHealth(t *testing.T) {
	summary := buildConfigSummary()
	if summary.RuleCount < 0 || summary.ProviderCount < 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	report := buildHealthReport()
	if report.CheckedAt.IsZero() || len(report.GeoFiles) != 4 || report.Status == "" {
		t.Fatalf("unexpected health report: %+v", report)
	}
	if report.RuleCheck.Total < 0 {
		t.Fatalf("unexpected rule checks: %+v", report.RuleCheck)
	}
}
