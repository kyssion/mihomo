package route

import (
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/metacubex/mihomo/config"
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

	rawRules := tunnel.Rules()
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
	for name, rawSubRules := range tunnel.SubRules() {
		items := make([]Rule, 0, len(rawSubRules))
		for index, rule := range rawSubRules {
			items = append(items, Rule{
				Index:   index,
				Type:    rule.RuleType().String(),
				Payload: rule.Payload(),
				Proxy:   rule.Adapter(),
				Size:    ruleSize(rule),
			})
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
	for _, rule := range tunnel.Rules() {
		if ruleWrapper, ok := rule.(constant.RuleWrapper); ok {
			ruleWrapper.ResetStats()
		}
	}
	ruleWindowTrackerInstance.reset()
	recordAudit(r, "rule", "rule.reset-stats", "rules", "重置全部规则命中统计", nil)
	render.NoContent(w, r)
}

// disableRules disable or enable rules by their indexes.
func disableRules(w http.ResponseWriter, r *http.Request) {
	// key: rule index, value: disabled
	var payload map[int]bool
	if err := render.DecodeJSON(r.Body, &payload); err != nil {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		recordAudit(r, "rule", "rule.disable", "rules", "请求参数无效", err)
		return
	}

	ruleMutationMu.Lock()
	defer ruleMutationMu.Unlock()

	if len(payload) != 0 {
		rules := tunnel.Rules()
		for index := range payload {
			if index < 0 || index >= len(rules) {
				render.Status(r, http.StatusBadRequest)
				render.JSON(w, r, newError(fmt.Sprintf("rule index %d is out of range", index)))
				recordAudit(r, "rule", "rule.disable", "rules", "规则索引越界", nil)
				return
			}
		}
		// Compute the persisted key set before mutating runtime state so a
		// persistence failure does not leave memory and service.yaml diverged.
		keys := make([]string, 0)
		seen := make(map[string]struct{})
		for index, rule := range rules {
			ruleWrapper, ok := rule.(constant.RuleWrapper)
			if !ok {
				continue
			}
			disabled := ruleWrapper.IsDisabled()
			if next, exists := payload[index]; exists {
				disabled = next
			}
			if !disabled {
				continue
			}
			key := RW.RuleKey(rule)
			if _, exists := seen[key]; exists {
				continue
			}
			seen[key] = struct{}{}
			keys = append(keys, key)
		}
		if m := configmanager.Current(); m != nil {
			if err := m.UpdateServiceOverrides(func(svc *config.ServiceConfig) {
				svc.DisabledRules = keys
			}); err != nil {
				render.Status(r, http.StatusInternalServerError)
				render.JSON(w, r, newError(err.Error()))
				recordAudit(r, "rule", "rule.disable", "rules", "持久化规则禁用状态失败", err)
				return
			}
		}
		for index, disabled := range payload {
			if index < 0 || index >= len(rules) {
				continue
			}
			if ruleWrapper, ok := rules[index].(constant.RuleWrapper); ok {
				ruleWrapper.SetDisabled(disabled)
			}
		}
	}

	detail := "更新规则启用/禁用状态"
	if len(payload) > 0 {
		detail = "更新规则状态: " + strconv.Itoa(len(payload)) + " 项"
	}
	recordAudit(r, "rule", "rule.disable", "rules", detail, nil)
	render.NoContent(w, r)
}

// resetDisabledRules re-enables all rules and clears persisted disabled keys.
func resetDisabledRules(w http.ResponseWriter, r *http.Request) {
	ruleMutationMu.Lock()
	defer ruleMutationMu.Unlock()
	if m := configmanager.Current(); m != nil {
		if err := m.UpdateServiceOverrides(func(svc *config.ServiceConfig) {
			svc.DisabledRules = nil
		}); err != nil {
			render.Status(r, http.StatusInternalServerError)
			render.JSON(w, r, newError(err.Error()))
			recordAudit(r, "rule", "rule.enable-all", "rules", "清除持久化禁用状态失败", err)
			return
		}
	}
	for _, rule := range tunnel.Rules() {
		if ruleWrapper, ok := rule.(constant.RuleWrapper); ok {
			ruleWrapper.SetDisabled(false)
		}
	}
	recordAudit(r, "rule", "rule.enable-all", "rules", "启用全部规则并清除持久化禁用状态", nil)
	render.NoContent(w, r)
}
