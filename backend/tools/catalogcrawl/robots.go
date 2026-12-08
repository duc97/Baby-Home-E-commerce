package main

import (
	"regexp"
	"strings"
)

// robots is the robots.txt rule group that applies to us (RFC 9309).
type robots struct {
	rules []robotsRule
}

type robotsRule struct {
	pattern string
	allow   bool
	re      *regexp.Regexp
}

// parseRobots keeps the group naming our product token, else the "*" group.
func parseRobots(txt, agent string) robots {
	type group struct {
		agents []string
		rules  []robotsRule
	}
	var groups []group
	lastWasAgent := false
	for _, line := range strings.Split(txt, "\n") {
		line, _, _ = strings.Cut(line, "#")
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, val = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(val)
		switch key {
		case "user-agent":
			if len(groups) == 0 || !lastWasAgent {
				groups = append(groups, group{})
			}
			g := &groups[len(groups)-1]
			g.agents = append(g.agents, strings.ToLower(val))
			lastWasAgent = true
		case "allow", "disallow":
			lastWasAgent = false
			if len(groups) == 0 || val == "" { // "Disallow:" with no path allows everything
				continue
			}
			g := &groups[len(groups)-1]
			g.rules = append(g.rules, robotsRule{pattern: val, allow: key == "allow", re: compilePattern(val)})
		default:
			lastWasAgent = false
		}
	}
	var star *group
	for i := range groups {
		for _, a := range groups[i].agents {
			if a == strings.ToLower(agent) {
				return robots{rules: groups[i].rules}
			}
			if a == "*" && star == nil {
				star = &groups[i]
			}
		}
	}
	if star != nil {
		return robots{rules: star.rules}
	}
	return robots{}
}

// compilePattern turns a robots path pattern into a regexp: '*' matches anything, a
// trailing '$' anchors the end, everything else is literal and matched as a prefix.
func compilePattern(p string) *regexp.Regexp {
	end := strings.HasSuffix(p, "$")
	p = strings.TrimSuffix(p, "$")
	parts := strings.Split(p, "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	expr := "^" + strings.Join(parts, ".*")
	if end {
		expr += "$"
	}
	return regexp.MustCompile(expr)
}

// allowed applies the most specific (longest) matching rule; on a tie Allow wins.
func (r robots) allowed(path string) bool {
	best, allow := -1, true
	for _, rule := range r.rules {
		if !rule.re.MatchString(path) {
			continue
		}
		if n := len(rule.pattern); n > best || (n == best && rule.allow) {
			best, allow = n, rule.allow
		}
	}
	return allow
}
