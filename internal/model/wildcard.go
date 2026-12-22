package model

import (
	"fmt"
	"strings"
)

// DomainWildcardPattern matches a lowercased host against a glob pattern
// where '*' matches any run of characters (including dots, zero or more) and
// '?' matches exactly one character. This mirrors mihomo's DOMAIN-WILDCARD.
func DomainWildcardPattern(pattern, host string) bool {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	host = strings.ToLower(host)
	if pattern == "" {
		return host == ""
	}
	if pattern == "*" || host == pattern {
		return true
	}
	// Iterative glob match with backtracking on the last '*'.
	p, h, star, mark := 0, 0, -1, 0
	for h < len(host) {
		switch {
		case p < len(pattern) && (pattern[p] == '?' || pattern[p] == host[h]):
			p++
			h++
		case p < len(pattern) && pattern[p] == '*':
			star = p
			mark = h
			p++
		case star >= 0:
			p = star + 1
			mark++
			h = mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

// DomainWildcardRegex converts a domain wildcard pattern into an anchored
// RE2 expression matching the same lowercased hosts. Used by kernels that
// have no native wildcard rule (sing-box).
func DomainWildcardRegex(pattern string) string {
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			// Collapse consecutive stars.
			if i > 0 && pattern[i-1] == '*' {
				continue
			}
			b.WriteString(".*")
		case '?':
			b.WriteString(".")
		default:
			b.WriteString(escapeRegexChar(pattern[i]))
		}
	}
	b.WriteString("$")
	return b.String()
}

func escapeRegexChar(c byte) string {
	switch c {
	case '.', '+', '(', ')', '|', '^', '$', '[', ']', '{', '}', '\\':
		return `\` + string(c)
	}
	return string(c)
}

// ValidateDomainWildcard checks one domain wildcard value: a non-empty
// pattern with only host characters plus '*' and '?', lowercase-independent.
func ValidateDomainWildcard(raw string) error {
	v := strings.TrimSpace(raw)
	if v == "" {
		return fmt.Errorf("值不能为空")
	}
	if strings.ContainsAny(v, " \t\r\n,/:\\[]{}();=\"'") {
		return fmt.Errorf("域名通配符「%s」包含非法字符，请勿包含空格、逗号、路径或括号", v)
	}
	parts := strings.Split(v, ".")
	if strings.Contains(v, "..") || parts[0] == "-" || parts[len(parts)-1] == "-" {
		return fmt.Errorf("域名通配符「%s」格式不正确", v)
	}
	if len(v) > 253 {
		return fmt.Errorf("域名通配符「%s」过长", v)
	}
	return nil
}
