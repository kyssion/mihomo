package wrapper

import (
	"testing"

	C "github.com/metacubex/mihomo/constant"
)

type stubRule struct {
	ruleType C.RuleType
	payload  string
	adapter  string
}

func (s stubRule) RuleType() C.RuleType { return s.ruleType }
func (s stubRule) Match(*C.Metadata, C.RuleMatchHelper) (bool, string) {
	return false, ""
}
func (s stubRule) Adapter() string         { return s.adapter }
func (s stubRule) Payload() string         { return s.payload }
func (s stubRule) ProviderNames() []string { return nil }

func TestRuleKeyStableAndApplyDisabled(t *testing.T) {
	ruleA := NewRuleWrapper(stubRule{ruleType: C.Domain, payload: "example.com", adapter: "Proxy"})
	ruleB := NewRuleWrapper(stubRule{ruleType: C.Domain, payload: "example.com", adapter: "Proxy"})
	ruleC := NewRuleWrapper(stubRule{ruleType: C.DomainSuffix, payload: "example.com", adapter: "Proxy"})
	ruleD := NewRuleWrapper(stubRule{ruleType: C.Domain, payload: "other.com", adapter: "Proxy"})

	keyA := RuleKey(ruleA)
	if keyA == "" || keyA != RuleKey(ruleB) {
		t.Fatalf("identical rules should have the same stable key: %q vs %q", keyA, RuleKey(ruleB))
	}
	if keyA == RuleKey(ruleC) || keyA == RuleKey(ruleD) {
		t.Fatal("rule key must include rule type, payload and target")
	}

	rules := []C.Rule{ruleA, ruleB, ruleC, ruleD}
	ApplyDisabled(rules, []string{keyA})
	if !ruleA.IsDisabled() || !ruleB.IsDisabled() {
		t.Fatal("ApplyDisabled should disable matching rules")
	}
	if ruleC.IsDisabled() || ruleD.IsDisabled() {
		t.Fatal("ApplyDisabled should not disable unrelated rules")
	}

	keys := DisabledRuleKeys(rules)
	if len(keys) != 1 || keys[0] != keyA {
		t.Fatalf("DisabledRuleKeys should deduplicate identical disabled rules, got %v", keys)
	}

	ruleE := NewRuleWrapper(stubRule{ruleType: C.Domain, payload: "third.com", adapter: "Proxy"})
	ApplyDisabled([]C.Rule{ruleE}, nil)
	if ruleE.IsDisabled() {
		t.Fatal("empty disabled list should leave new rules enabled")
	}
}

func TestLegacyKeysMigrateOnEdit(t *testing.T) {
	rule := stubRule{ruleType: C.Domain, payload: "example.com", adapter: "Proxy"}
	first := NewIndexedRuleWrapper(rule, "rules", "first", 0)
	second := NewIndexedRuleWrapper(rule, "rules", "first", 1)
	rules := []C.Rule{first, second}
	ApplyDisabled(rules, []string{RuleKey(rule)})
	if !first.IsDisabled() || !second.IsDisabled() {
		t.Fatal("legacy configuration lost its disabled scope")
	}
	first.SetDisabled(false)
	keys := DisabledRuleKeys(rules)
	second.SetDisabled(false)
	ApplyDisabled(rules, keys)
	if first.IsDisabled() || !second.IsDisabled() {
		t.Fatal("edited key still affects both occurrences")
	}
}
