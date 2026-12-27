package wrapper

import (
	"crypto/sha256"
	"encoding/hex"

	C "github.com/metacubex/mihomo/constant"
)

// RuleKey returns a stable identifier for a rule based on its type, payload and
// target. It is used to persist disabled rules across config reloads.
func RuleKey(rule C.Rule) string {
	if ruleWrapper, ok := rule.(C.RuleWrapper); ok {
		rule = ruleWrapper.Unwrap()
	}
	sum := sha256.Sum256([]byte(rule.RuleType().String() + "\n" + rule.Payload() + "\n" + rule.Adapter()))
	return hex.EncodeToString(sum[:])
}

// ApplyDisabled applies persisted disabled rule keys to wrapped rules.
func ApplyDisabled(rules []C.Rule, keys []string) {
	if len(keys) == 0 {
		return
	}
	set := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		set[key] = struct{}{}
	}
	for _, rule := range rules {
		ruleWrapper, ok := rule.(C.RuleWrapper)
		if !ok {
			continue
		}
		_, disabled := set[RuleKey(rule)]
		ruleWrapper.SetDisabled(disabled)
	}
}

// DisabledRuleKeys returns stable keys for all currently disabled wrapped
// rules, preserving rule order and deduplicating identical rules.
func DisabledRuleKeys(rules []C.Rule) []string {
	keys := make([]string, 0)
	seen := make(map[string]struct{})
	for _, rule := range rules {
		ruleWrapper, ok := rule.(C.RuleWrapper)
		if !ok || !ruleWrapper.IsDisabled() {
			continue
		}
		key := RuleKey(rule)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	return keys
}
