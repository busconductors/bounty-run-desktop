package features

import (
	"regexp"
	"strings"
)

// cveRE also catches the typographic dashes a model may write.
var cveRE = regexp.MustCompile(`(?i)CVE[-\x{2010}-\x{2015}\x{2212}]\d{4}[-\x{2010}-\x{2015}\x{2212}]\d+`)

var (
	emptyBrackets = regexp.MustCompile(`[ \t]*(\([\s,;/&]*(and[\s,;/&]*)?\)|\[[\s,;/&]*\])`)
	danglingList  = regexp.MustCompile(`[ \t]*[,;/&]?[ \t]*([)\]])`)
	spaceBefore   = regexp.MustCompile(`[ \t]+([.,;:])`)
	spaceRuns     = regexp.MustCompile(`[ \t]{2,}`)
)

// cveSet is the CVE ids the scanner itself named for a finding.
type cveSet map[string]bool

func canonicalCVE(id string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r >= 0x2010 && r <= 0x2015 || r == 0x2212 {
			return '-'
		}
		return r
	}, id))
}

// add records every CVE id found in text.
func (c cveSet) add(text string) {
	for _, id := range cveRE.FindAllString(text, -1) {
		c[canonicalCVE(id)] = true
	}
}

// invented reports whether s names a CVE that is not in the set.
func (c cveSet) invented(s string) bool {
	for _, id := range cveRE.FindAllString(s, -1) {
		if !c[canonicalCVE(id)] {
			return true
		}
	}
	return false
}

// strip removes the CVE ids that are not in the set and tidies what is left.
func (c cveSet) strip(s string) string {
	if !c.invented(s) {
		return s
	}
	s = cveRE.ReplaceAllStringFunc(s, func(id string) string {
		if c[canonicalCVE(id)] {
			return id
		}
		return ""
	})
	s = emptyBrackets.ReplaceAllString(s, "")
	s = danglingList.ReplaceAllString(s, "$1")
	s = spaceRuns.ReplaceAllString(s, " ")
	s = spaceBefore.ReplaceAllString(s, "$1")
	return strings.TrimSpace(s)
}
