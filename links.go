package main

import (
	"regexp"
	"strings"
)

var urlRe = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s<>"]+`)

type textPart struct {
	text string
	url  string // non-empty for a link
}

// splitLinks cuts text into plain runs and URLs; trailing punctuation stays outside the link.
func splitLinks(s string) []textPart {
	locs := urlRe.FindAllStringIndex(s, -1)
	if locs == nil {
		return nil
	}
	var parts []textPart
	prev := 0
	for _, l := range locs {
		start, end := l[0], l[1]
		for end > start && strings.ContainsRune(".,;:!?)]}'’", rune(s[end-1])) {
			if s[end-1] == ')' && strings.Count(s[start:end], "(") >= strings.Count(s[start:end], ")") {
				break
			}
			end--
		}
		if start > prev {
			parts = append(parts, textPart{text: s[prev:start]})
		}
		u := s[start:end]
		href := u
		if !strings.HasPrefix(strings.ToLower(u), "http") {
			href = "https://" + u
		}
		parts = append(parts, textPart{text: u, url: href})
		prev = end
	}
	if prev < len(s) {
		parts = append(parts, textPart{text: s[prev:]})
	}
	return parts
}
