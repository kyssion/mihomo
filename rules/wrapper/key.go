package wrapper

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	C "github.com/metacubex/mihomo/constant"
)

// NewIndexedRuleWrapper distinguishes identical rules within a group. The
// occurrence counts only equal definitions, so unrelated insertions are safe.
func NewIndexedRuleWrapper(rule C.Rule, group, definition string, occurrence int) C.RuleWrapper {
	sum := sha256.Sum256([]byte(strconv.Quote(group) + "\n" + definition))
	key := "v2:" + hex.EncodeToString(sum[:]) + ":" + strconv.Itoa(occurrence)
	return &RuleWrapper{Rule: rule, key: key}
}

func RuleKey(rule C.Rule) string {
	if r, ok := rule.(*RuleWrapper); ok && r.key != "" {
		return r.key
	}
	return legacyRuleKey(rule)
}

func legacyRuleKey(rule C.Rule) string {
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
	hasLegacy := false
	for _, key := range keys {
		set[key] = struct{}{}
		hasLegacy = hasLegacy || len(key) == sha256.Size*2
	}
	for _, rule := range rules {
		ruleWrapper, ok := rule.(C.RuleWrapper)
		if !ok {
			continue
		}
		_, disabled := set[RuleKey(rule)]
		// Older service.yaml entries encoded no group or occurrence. Preserve
		// their old scope until the next edit writes explicit per-rule keys.
		if !disabled && hasLegacy {
			_, disabled = set[legacyRuleKey(rule)]
		}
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
