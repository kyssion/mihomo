package route

import (
	"strconv"
	"strings"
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
	lastStamp int64
	buckets   [ruleWindowBucketCount]ruleWindowBucket
}

// Keep the hot counters contiguous. Only rules that change need buckets.
type ruleSample struct {
	rule         C.RuleWrapper
	key          string
	hits, misses uint64
	window       *ruleWindowStat
}

type ruleWindowTracker struct {
	mu         sync.Mutex
	started    bool
	generation uint64
	samples    []ruleSample
	stats      map[string]*ruleWindowStat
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
	key := RW.RuleKey(rule)
	// Indexed wrappers already include the group and occurrence in their key.
	if strings.HasPrefix(key, "v2:") {
		return key
	}
	return strconv.Itoa(index) + ":" + key
}

func subRuleWindowKey(group string, index int, rule C.Rule) string {
	key := ruleWindowKey(index, rule)
	if strings.HasPrefix(key, "v2:") {
		return key
	}
	return "sub:" + group + ":" + key
}

func (t *ruleWindowTracker) index(rules []C.Rule, groups map[string][]C.Rule, generation uint64) {
	n := len(rules)
	for _, items := range groups {
		n += len(items)
	}
	t.samples = make([]ruleSample, 0, n)
	t.stats = make(map[string]*ruleWindowStat)
	t.generation = generation
	add := func(group string, items []C.Rule) {
		for i, rule := range items {
			wrapper, ok := rule.(C.RuleWrapper)
			if !ok {
				continue
			}
			sample := ruleSample{rule: wrapper}
			if group == "" {
				sample.key = ruleWindowKey(i, rule)
			} else {
				sample.key = subRuleWindowKey(group, i, rule)
			}
			if !t.started {
				// Do not attribute pre-existing totals to the first time window.
				sample.hits, sample.misses = wrapper.HitCount(), wrapper.MissCount()
			}
			t.samples = append(t.samples, sample)
		}
	}
	add("", rules)
	for name, items := range groups {
		add(name, items)
	}
	t.started = true
}

func (t *ruleWindowTracker) sample() {
	t.mu.Lock()
	defer t.mu.Unlock()
	rules, groups, generation := tunnel.RuleTables()
	if t.samples == nil || t.generation != generation {
		t.index(rules, groups, generation)
	}
	stamp := time.Now().Unix() / ruleWindowBucketSeconds
	idx := stamp % ruleWindowBucketCount
	for i := range t.samples {
		s := &t.samples[i]
		hits, misses := s.rule.HitCount(), s.rule.MissCount()
		if hits == s.hits && misses == s.misses {
			if s.window != nil && stamp-s.window.lastStamp >= ruleWindowBucketCount {
				delete(t.stats, s.key)
				s.window = nil
			}
			continue
		}
		if s.window == nil {
			s.window = &ruleWindowStat{}
			t.stats[s.key] = s.window
		}
		s.window.lastStamp = stamp
		bucket := &s.window.buckets[idx]
		if bucket.stamp != stamp {
			*bucket = ruleWindowBucket{stamp: stamp}
		}
		if hits > s.hits {
			bucket.hits += hits - s.hits
		}
		if misses > s.misses {
			bucket.misses += misses - s.misses
		}
		s.hits, s.misses = hits, misses
	}
}

func (t *ruleWindowTracker) reset() {
	t.mu.Lock()
	t.stats = nil
	t.samples = nil
	t.started = true // Reloaded or explicitly reset counters start at zero.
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
