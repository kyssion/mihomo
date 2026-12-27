package route

import (
	"strconv"
	"sync"
	"time"

	C "github.com/metacubex/mihomo/constant"
	RW "github.com/metacubex/mihomo/rules/wrapper"
	"github.com/metacubex/mihomo/tunnel"
)

const (
	ruleWindowBucketSeconds = 10
	ruleWindowBucketCount   = 32
	ruleWindowMaxSeconds    = 300
)

type ruleWindowBucket struct {
	stamp  int64
	hits   uint64
	misses uint64
}

type ruleWindowStat struct {
	initialized bool
	lastHits    uint64
	lastMisses  uint64
	lastSeen    time.Time
	buckets     [ruleWindowBucketCount]ruleWindowBucket
}

type ruleWindowTracker struct {
	mu    sync.Mutex
	stats map[string]*ruleWindowStat
}

var (
	ruleWindowTrackerInstance = &ruleWindowTracker{stats: map[string]*ruleWindowStat{}}
	ruleWindowStartOnce       sync.Once
)

func startRuleWindowTracker() {
	ruleWindowStartOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for range ticker.C {
				ruleWindowTrackerInstance.sample()
			}
		}()
	})
}

func ruleWindowKey(index int, rule C.Rule) string {
	return strconv.Itoa(index) + ":" + RW.RuleKey(rule)
}

func subRuleWindowKey(group string, index int, rule C.Rule) string {
	return "sub:" + group + ":" + strconv.Itoa(index) + ":" + RW.RuleKey(rule)
}

func (t *ruleWindowTracker) updateStat(key string, rule C.Rule, now time.Time, stamp int64, bucketIndex int) {
	stat := t.stats[key]
	if stat == nil {
		stat = &ruleWindowStat{}
		t.stats[key] = stat
	}
	var hits, misses uint64
	if ruleWrapper, ok := rule.(C.RuleWrapper); ok {
		hits = ruleWrapper.HitCount()
		misses = ruleWrapper.MissCount()
	}
	if !stat.initialized {
		// Avoid attributing cumulative counters from before tracking began
		// into the first time window bucket.
		stat.initialized = true
		stat.lastHits = hits
		stat.lastMisses = misses
		stat.lastSeen = now
		return
	}
	var deltaHits, deltaMisses uint64
	if hits >= stat.lastHits {
		deltaHits = hits - stat.lastHits
	}
	if misses >= stat.lastMisses {
		deltaMisses = misses - stat.lastMisses
	}
	stat.lastHits = hits
	stat.lastMisses = misses
	stat.lastSeen = now
	if deltaHits > 0 || deltaMisses > 0 {
		bucket := &stat.buckets[bucketIndex]
		if bucket.stamp != stamp {
			bucket.stamp = stamp
			bucket.hits = 0
			bucket.misses = 0
		}
		bucket.hits += deltaHits
		bucket.misses += deltaMisses
	}
}

func (t *ruleWindowTracker) sample() {
	rules := tunnel.Rules()
	subRules := tunnel.SubRules()
	now := time.Now()
	stamp := now.Unix() / ruleWindowBucketSeconds
	bucketIndex := int(stamp % ruleWindowBucketCount)

	t.mu.Lock()
	defer t.mu.Unlock()
	for index, rule := range rules {
		t.updateStat(ruleWindowKey(index, rule), rule, now, stamp, bucketIndex)
	}
	for group, items := range subRules {
		for index, rule := range items {
			t.updateStat(subRuleWindowKey(group, index, rule), rule, now, stamp, bucketIndex)
		}
	}
	for key, stat := range t.stats {
		if now.Sub(stat.lastSeen) > 6*time.Minute {
			delete(t.stats, key)
		}
	}
}

func (t *ruleWindowTracker) reset() {
	t.mu.Lock()
	t.stats = map[string]*ruleWindowStat{}
	t.mu.Unlock()
}

// ResetRuleWindowStats clears sliding-window rule counters, for example after
// the active rule set is replaced by a configuration reload.
func ResetRuleWindowStats() {
	ruleWindowTrackerInstance.reset()
}

func (t *ruleWindowTracker) windowFor(key string, windowSeconds int) (uint64, uint64) {
	if windowSeconds <= 0 {
		return 0, 0
	}
	if windowSeconds > ruleWindowMaxSeconds {
		windowSeconds = ruleWindowMaxSeconds
	}
	nowStamp := time.Now().Unix() / ruleWindowBucketSeconds
	bucketSpan := int64((windowSeconds + ruleWindowBucketSeconds - 1) / ruleWindowBucketSeconds)
	minStamp := nowStamp - bucketSpan + 1

	t.mu.Lock()
	defer t.mu.Unlock()
	stat := t.stats[key]
	if stat == nil {
		return 0, 0
	}
	var hits, misses uint64
	for _, bucket := range stat.buckets {
		if bucket.stamp < minStamp || bucket.stamp > nowStamp {
			continue
		}
		hits += bucket.hits
		misses += bucket.misses
	}
	return hits, misses
}
