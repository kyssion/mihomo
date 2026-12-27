// Package redact provides helpers to remove secrets and sensitive URL data
// from logs, audit records and exported diagnostics.
package redact

import (
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var (
	urlPattern    = regexp.MustCompile(`https?://[^\s"'<>]+`)
	bearerPattern = regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._~+/=-]+`)
	kvPattern     = regexp.MustCompile(`(?i)((?:secret|token|password|passwd|api[_-]?key|private[_-]?key|psk|uuid)\s*[:=]\s*)([^\s,;'"\]]+)`)
	authPattern   = regexp.MustCompile(`(?i)(authorization\s*[:=]\s*)([A-Za-z][A-Za-z0-9_-]*)\s+([^\s,;'"\]]+)`)
)

// URL masks userinfo, query values and fragments of a URL.
func URL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		if idx := strings.IndexAny(raw, "?#"); idx >= 0 {
			raw = raw[:idx]
		}
		return raw
	}
	if u.User != nil {
		u.User = nil
	}
	if u.RawQuery != "" {
		values := u.Query()
		keys := make([]string, 0, len(values))
		for key := range values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			parts = append(parts, url.QueryEscape(key)+"=***")
		}
		u.RawQuery = strings.Join(parts, "&")
	}
	if u.Fragment != "" {
		u.Fragment = "***"
	}
	return u.String()
}

// Text redacts URLs, bearer tokens and common secret key/value patterns from
// free-form text while keeping the surrounding message readable.
func Text(s string) string {
	if s == "" {
		return s
	}
	s = urlPattern.ReplaceAllStringFunc(s, func(match string) string {
		suffix := ""
		for len(match) > 0 {
			last := match[len(match)-1]
			if strings.ContainsRune(").,;。，；）】]", rune(last)) {
				suffix = string(last) + suffix
				match = match[:len(match)-1]
				continue
			}
			break
		}
		return URL(match) + suffix
	})
	s = bearerPattern.ReplaceAllString(s, "${1}***")
	s = authPattern.ReplaceAllString(s, "${1}${2} ***")
	s = kvPattern.ReplaceAllString(s, "${1}***")
	return s
}
