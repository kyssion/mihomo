package route

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/hub/configmanager"
	RW "github.com/metacubex/mihomo/rules/wrapper"
	"github.com/metacubex/mihomo/tunnel"

	"github.com/metacubex/chi"
	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
)

var ruleMutationMu sync.Mutex

func ruleRouter() http.Handler {
	startRuleWindowTracker()
	r := chi.NewRouter()
	r.Get("/", getRules)
	if !embedMode { // disallow update/patch rules in embed mode
		r.Patch("/disable", disableRules)
		r.Delete("/disable", resetDisabledRules)
		r.Post("/reset", resetRuleStats)
	}
	return r
}

type Rule struct {
	Index   int    `json:"index"`
	Type    string `json:"type"`
	Payload string `json:"payload"`
	Proxy   string `json:"proxy"`
	Size    int    `json:"size"`

	// Extra contains information from RuleWrapper
	Extra *RuleExtra `json:"extra,omitempty"`
}

type RuleExtra struct {
	Disabled     bool      `json:"disabled"`
	HitCount     uint64    `json:"hitCount"`
	HitAt        time.Time `json:"hitAt"`
	MissCount    uint64    `json:"missCount"`
	MissAt       time.Time `json:"missAt"`
	WindowHits   uint64    `json:"windowHits,omitempty"`
	WindowMisses uint64    `json:"windowMisses,omitempty"`
}

func ruleSize(rule constant.Rule) int {
	if rule.RuleType() == constant.GEOIP || rule.RuleType() == constant.GEOSITE {
		if group, ok := rule.(constant.RuleGroup); ok {
			return group.GetRecodeSize()
		}
	}
	return -1
}

func getRules(w http.ResponseWriter, r *http.Request) {
	window := 0
	if windowStr := r.URL.Query().Get("window"); windowStr != "" {
		parsed, err := strconv.Atoi(windowStr)
		if err != nil || parsed < 0 || parsed > ruleWindowMaxSeconds {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, newError("window must be between 0 and 300 seconds"))
			return
		}
		window = parsed
	}

	rawRules, rawGroups, _ := tunnel.RuleTables()
	rules := make([]Rule, 0, len(rawRules))
	for index, rule := range rawRules {
		item := Rule{
			Index:   index,
			Type:    rule.RuleType().String(),
			Payload: rule.Payload(),
			Proxy:   rule.Adapter(),
			Size:    -1,
		}
		if ruleWrapper, ok := rule.(constant.RuleWrapper); ok {
			extra := &RuleExtra{
				Disabled:  ruleWrapper.IsDisabled(),
				HitCount:  ruleWrapper.HitCount(),
				HitAt:     ruleWrapper.HitAt(),
				MissCount: ruleWrapper.MissCount(),
				MissAt:    ruleWrapper.MissAt(),
			}
			if window > 0 {
				extra.WindowHits, extra.WindowMisses = ruleWindowTrackerInstance.windowFor(ruleWindowKey(index, rule), window)
			}
			item.Extra = extra
			rule = ruleWrapper.Unwrap() // unwrap RuleWrapper
		}
		item.Size = ruleSize(rule)
		rules = append(rules, item)
	}

	subRuleGroups := make(map[string][]Rule)
	for name, rawSubRules := range rawGroups {
		items := make([]Rule, 0, len(rawSubRules))
		for index, rule := range rawSubRules {
			item := Rule{
				Index:   index,
				Type:    rule.RuleType().String(),
				Payload: rule.Payload(),
				Proxy:   rule.Adapter(),
				Size:    -1,
			}
			if ruleWrapper, ok := rule.(constant.RuleWrapper); ok {
				extra := &RuleExtra{
					Disabled:  ruleWrapper.IsDisabled(),
					HitCount:  ruleWrapper.HitCount(),
					HitAt:     ruleWrapper.HitAt(),
					MissCount: ruleWrapper.MissCount(),
					MissAt:    ruleWrapper.MissAt(),
				}
				if window > 0 {
					extra.WindowHits, extra.WindowMisses = ruleWindowTrackerInstance.windowFor(
						subRuleWindowKey(name, index, rule), window,
					)
				}
				item.Extra = extra
				rule = ruleWrapper.Unwrap()
			}
			item.Size = ruleSize(rule)
			items = append(items, item)
		}
		subRuleGroups[name] = items
	}

	render.JSON(w, r, render.M{
		"rules":    rules,
		"subRules": subRuleGroups,
		"window":   window,
	})
}

func resetRuleStats(w http.ResponseWriter, r *http.Request) {
	rules, groups, _ := tunnel.RuleTables()
	for _, rule := range rules {
		if ruleWrapper, ok := rule.(constant.RuleWrapper); ok {
			ruleWrapper.ResetStats()
		}
	}
	for _, group := range groups {
		for _, rule := range group {
			if ruleWrapper, ok := rule.(constant.RuleWrapper); ok {
				ruleWrapper.ResetStats()
			}
		}
	}
	ruleWindowTrackerInstance.reset()
	recordAudit(r, "rule", "rule.reset-stats", "rules", "重置全部规则命中统计", nil)
	render.NoContent(w, r)
}

type ruleDisableUpdate struct {
	Rules    map[int]bool
	SubRules map[string]map[int]bool
}

func decodeRuleDisableUpdate(r *http.Request) (ruleDisableUpdate, error) {
	var raw map[string]json.RawMessage
	if err := render.DecodeJSON(r.Body, &raw); err != nil {
		return ruleDisableUpdate{}, err
	}
	update := ruleDisableUpdate{Rules: map[int]bool{}, SubRules: map[string]map[int]bool{}}
	if raw["rules"] != nil || raw["subRules"] != nil {
		if raw["rules"] != nil {
			if err := json.Unmarshal(raw["rules"], &update.Rules); err != nil {
				return ruleDisableUpdate{}, err
			}
		}
		if raw["subRules"] != nil {
			if err := json.Unmarshal(raw["subRules"], &update.SubRules); err != nil {
				return ruleDisableUpdate{}, err
			}
		}
		return update, nil
	}
	// Backward-compatible legacy payload: {"<top-level index>": true}.
	for key, value := range raw {
		index, err := strconv.Atoi(key)
		if err != nil {
			return ruleDisableUpdate{}, fmt.Errorf("invalid rule index %q", key)
		}
		var disabled bool
		if err := json.Unmarshal(value, &disabled); err != nil {
			return ruleDisableUpdate{}, err
		}
		update.Rules[index] = disabled
	}
	return update, nil
}

func collectDisabledRuleKeys(rules []constant.Rule, subRules map[string][]constant.Rule, update ruleDisableUpdate) []string {
	keys := make([]string, 0)
	seen := make(map[string]struct{})
	add := func(rule constant.Rule, hasOverride, override bool) {
		ruleWrapper, ok := rule.(constant.RuleWrapper)
		if !ok {
			return
		}
		disabled := ruleWrapper.IsDisabled()
		if hasOverride {
			disabled = override
		}
		if !disabled {
			return
		}
		key := RW.RuleKey(rule)
		if _, exists := seen[key]; exists {
			return
		}
		seen[key] = struct{}{}
		keys = append(keys, key)
	}
	for index, rule := range rules {
		override, hasOverride := update.Rules[index]
		add(rule, hasOverride, override)
	}
	groups := make([]string, 0, len(subRules))
	for name := range subRules {
		groups = append(groups, name)
	}
	sort.Strings(groups)
	for _, name := range groups {
		groupUpdates := update.SubRules[name]
		for index, rule := range subRules[name] {
			override, hasOverride := groupUpdates[index]
			add(rule, hasOverride, override)
		}
	}
	return keys
}

// disableRules disables or enables rules by top-level index or sub-rule group/index.
func disableRules(w http.ResponseWriter, r *http.Request) {
	update, err := decodeRuleDisableUpdate(r)
	if err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "rule", "rule.disable", "rules", "请求参数无效", err)
		return
	}

	updateCount := len(update.Rules)
	for _, items := range update.SubRules {
		updateCount += len(items)
	}
	var invalid bool
	var rules []constant.Rule
	var subRules map[string][]constant.Rule
	prepare := func() ([]string, error) {
		rules, subRules = tunnel.Rules(), tunnel.SubRules()
		invalid = true
		for index := range update.Rules {
			if index < 0 || index >= len(rules) {
				return nil, fmt.Errorf("rule index %d is out of range", index)
			}
		}
		for group, changes := range update.SubRules {
			items, ok := subRules[group]
			if !ok {
				return nil, fmt.Errorf("sub-rule group %q not found", group)
			}
			for index := range changes {
				if index < 0 || index >= len(items) {
					return nil, fmt.Errorf("sub-rule %s[%d] index is out of range", group, index)
				}
			}
		}
		invalid = false
		return collectDisabledRuleKeys(rules, subRules, update), nil
	}
	publish := func() {
		for index, disabled := range update.Rules {
			if rw, ok := rules[index].(constant.RuleWrapper); ok {
				rw.SetDisabled(disabled)
			}
		}
		for group, changes := range update.SubRules {
			for index, disabled := range changes {
				if rw, ok := subRules[group][index].(constant.RuleWrapper); ok {
					rw.SetDisabled(disabled)
				}
			}
		}
	}
	if updateCount == 0 {
		_, err = prepare()
	} else {
		err = editDisabledRules(prepare, publish)
	}
	if err != nil {
		status, detail := http.StatusInternalServerError, "持久化规则禁用状态失败"
		if invalid {
			status, detail = http.StatusBadRequest, "规则索引或分组无效"
		}
		render.Status(r, status)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "rule", "rule.disable", "rules", detail, err)
		return
	}

	detail := "更新规则启用/禁用状态"
	if updateCount != 0 {
		detail = "更新规则状态: " + strconv.Itoa(updateCount) + " 项"
	}
	recordAudit(r, "rule", "rule.disable", "rules", detail, nil)
	render.NoContent(w, r)
}

func editDisabledRules(prepare func() ([]string, error), publish func()) error {
	ruleMutationMu.Lock()
	defer ruleMutationMu.Unlock()
	if m := configmanager.Current(); m != nil {
		return m.EditDisabledRules(prepare, publish)
	}
	if _, err := prepare(); err != nil {
		return err
	}
	publish()
	return nil
}

// resetDisabledRules re-enables all rules and clears persisted disabled keys.
func resetDisabledRules(w http.ResponseWriter, r *http.Request) {
	err := editDisabledRules(func() ([]string, error) { return nil, nil }, func() {
		enable := func(rules []constant.Rule) {
			for _, rule := range rules {
				if rw, ok := rule.(constant.RuleWrapper); ok {
					rw.SetDisabled(false)
				}
			}
		}
		enable(tunnel.Rules())
		for _, group := range tunnel.SubRules() {
			enable(group)
		}
	})
	if err != nil {
		render.Status(r, http.StatusInternalServerError)
		render.JSON(w, r, newError(err.Error()))
		recordAudit(r, "rule", "rule.enable-all", "rules", "清除持久化禁用状态失败", err)
		return
	}
	recordAudit(r, "rule", "rule.enable-all", "rules", "启用全部规则并清除持久化禁用状态", nil)
	render.NoContent(w, r)
}
