package config

import (
	"path/filepath"
	"strings"
)

// Match returns the org whose dirs contain dir, or nil. A pattern matches
// its own folder and everything below it; each path segment may use glob
// syntax (`~/github.com/Acme-*`). The most specific pattern wins: the
// one with the most segments, then the one with fewer wildcards.
func (c *Config) Match(dir string) *Org {
	dir = filepath.Clean(dir)
	var (
		best      *Org
		bestSegs  = -1
		bestWilds = 0
	)
	for _, o := range c.Orgs {
		for _, pat := range o.Dirs {
			segs, wilds, ok := matchPrefix(filepath.Clean(ExpandHome(pat)), dir)
			if !ok {
				continue
			}
			if segs > bestSegs || (segs == bestSegs && wilds < bestWilds) {
				best, bestSegs, bestWilds = o, segs, wilds
			}
		}
	}
	return best
}

func matchPrefix(pat, dir string) (segs, wilds int, ok bool) {
	pp := strings.Split(pat, string(filepath.Separator))
	dp := strings.Split(dir, string(filepath.Separator))
	if len(dp) < len(pp) {
		return 0, 0, false
	}
	for i, p := range pp {
		m, err := filepath.Match(p, dp[i])
		if err != nil || !m {
			// macOS folders are case-insensitive; let the case slide.
			m, err = filepath.Match(strings.ToLower(p), strings.ToLower(dp[i]))
			if err != nil || !m {
				return 0, 0, false
			}
		}
		if strings.ContainsAny(p, "*?[") {
			wilds++
		}
	}
	return len(pp), wilds, true
}
