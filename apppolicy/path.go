package apppolicy

import (
	"strings"
)

const (
	ModeAllowlist = "allowlist"
	ModeDenylist  = "denylist"
	ModeFull      = "full"
)

type PathRule struct {
	Methods []string `json:"methods"`
	Path    string   `json:"path"`
}

// MatchPath reports whether method+path is allowed under mode/rules.
// mode=full always allows. allowlist allows only matching rules.
// denylist allows everything except matching rules.
func MatchPath(mode string, rules []PathRule, method, path string) bool {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeFull:
		return true
	case ModeDenylist:
		return !ruleHits(rules, method, path)
	default:
		return ruleHits(rules, method, path)
	}
}

func ruleHits(rules []PathRule, method, path string) bool {
	method = strings.ToUpper(strings.TrimSpace(method))
	path = normalizePath(path)
	if method == "" || path == "" {
		return false
	}
	for _, rule := range rules {
		if !methodAllowed(rule.Methods, method) {
			continue
		}
		if matchPathPattern(normalizePath(rule.Path), path) {
			return true
		}
	}
	return false
}

func methodAllowed(methods []string, method string) bool {
	if len(methods) == 0 {
		return true
	}
	for _, item := range methods {
		item = strings.ToUpper(strings.TrimSpace(item))
		if item == "" || item == "*" {
			return true
		}
		if item == method {
			return true
		}
	}
	return false
}

func normalizePath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	if i := strings.IndexByte(path, '?'); i >= 0 {
		path = path[:i]
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	parts := strings.Split(path, "/")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if len(out) > 0 {
				out = out[:len(out)-1]
			}
			continue
		}
		out = append(out, part)
	}
	if len(out) == 0 {
		return "/"
	}
	return "/" + strings.Join(out, "/")
}

func matchPathPattern(pattern, path string) bool {
	if pattern == path {
		return true
	}
	patternParts := splitPath(pattern)
	pathParts := splitPath(path)
	return matchSegments(patternParts, pathParts)
}

func splitPath(path string) []string {
	path = strings.TrimPrefix(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(path, "/")
}

func matchSegments(pattern, path []string) bool {
	pi, si := 0, 0
	for pi < len(pattern) {
		if pattern[pi] == "**" {
			if pi == len(pattern)-1 {
				return true
			}
			for ; si <= len(path); si++ {
				if matchSegments(pattern[pi+1:], path[si:]) {
					return true
				}
			}
			return false
		}
		if si >= len(path) {
			return false
		}
		if pattern[pi] != "*" && pattern[pi] != path[si] {
			return false
		}
		pi++
		si++
	}
	return si == len(path)
}
