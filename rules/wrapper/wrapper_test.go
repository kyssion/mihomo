package wrapper

import (
	"testing"
	"time"
)

func TestRuleWrapperResetStats(t *testing.T) {
	r := &RuleWrapper{}
	r.Hit()
	r.Miss()
	if r.HitCount() != 1 || r.MissCount() != 1 {
		t.Fatalf("unexpected counts before reset: hit=%d miss=%d", r.HitCount(), r.MissCount())
	}
	r.ResetStats()
	if r.HitCount() != 0 || r.MissCount() != 0 {
		t.Fatalf("unexpected counts after reset: hit=%d miss=%d", r.HitCount(), r.MissCount())
	}
	if !r.HitAt().Equal(time.Unix(0, 0)) || !r.MissAt().Equal(time.Unix(0, 0)) {
		t.Fatalf("unexpected timestamps after reset: hit=%v miss=%v", r.HitAt(), r.MissAt())
	}
}
