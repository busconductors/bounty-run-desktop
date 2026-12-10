package catalog

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/busconductors/bounty-run/core/engine"
	"github.com/busconductors/bounty-run/core/textsafe"
)

// Fields of a Change.
const (
	FieldProgram    = "program"
	FieldScopeAllow = "scopeAllow"
	FieldScopeDeny  = "scopeDeny"
	FieldHeaders    = "headers"
	FieldRateLimit  = "rateLimit"
	FieldIntensity  = "intensity"
	FieldStages     = "stages"
)

const (
	maxRule  = 253
	maxRegex = 500
	maxRules = 200
)

// Patch is a proposed change to a launch request, from a source that is not
// trusted. It can only name the program, set scope rules, add headers, set a
// rate limit or intensity ceiling and turn stages off: it cannot turn any on.
type Patch struct {
	Program    string   `json:"program"`
	ScopeAllow []string `json:"scopeAllow"`
	ScopeDeny  []string `json:"scopeDeny"`
	Headers    []string `json:"headers"`
	RateLimit  float64  `json:"rateLimit"` // 0 proposes nothing
	Intensity  string   `json:"intensity"` // "" proposes nothing
	SkipStages []string `json:"skipStages"`
}

// Change is one field the patch would alter. Raises marks a change that makes
// the scan more aggressive or reach further; Why says how.
type Change struct {
	Field  string   `json:"field"`
	Label  string   `json:"label"`
	Before []string `json:"before"`
	After  []string `json:"after"`
	Raises bool     `json:"raises"`
	Why    string   `json:"why"`
}

// FieldError is a proposed value that was refused. Messages never quote a
// header, which may carry a credential.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// PatchResult is the validated difference a patch makes to a request. Request
// and Preview have every change applied. Nothing is saved or started.
type PatchResult struct {
	Changes []Change      `json:"changes"`
	Errors  []FieldError  `json:"errors"`
	Request Request       `json:"request"`
	Preview PreviewResult `json:"preview"`
}

// ValidateScopeRule checks s against the engine's scope grammar
// (runner/scope.py parse_rule): a host, *.domain, a CIDR or re:<regex>. The
// engine reads anything else as an exact host that never matches, so it is
// refused here.
func ValidateScopeRule(s string) error {
	if s == "" || strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) }) {
		return errors.New("must be one non-empty line")
	}
	if body, ok := strings.CutPrefix(s, "re:"); ok {
		if body == "" || len(body) > maxRegex {
			return fmt.Errorf("the expression must be 1 to %d characters", maxRegex)
		}
		if _, err := regexp.Compile(body); err != nil {
			return errors.New("not a valid regular expression")
		}
		return nil
	}
	bad := errors.New("not a host, *.domain, CIDR or re: expression")
	if len(s) > maxRule || strings.ContainsFunc(s, unicode.IsSpace) {
		return bad
	}
	if strings.Contains(s, "/") {
		if _, _, err := net.ParseCIDR(s); err != nil {
			return errors.New("a rule holds no URL or path: use a host, a CIDR or re:")
		}
		return nil
	}
	if net.ParseIP(s) != nil {
		return nil
	}
	host := strings.TrimPrefix(strings.ToLower(s), "*.")
	// NormalizeTarget strips ports and schemes, so require it to change nothing.
	if d, err := engine.NormalizeTarget(host); err != nil || d != strings.TrimSuffix(host, ".") {
		return bad
	}
	return nil
}

// withinTarget reports whether rule can only match the target or its
// subdomains (or addresses inside an IP or CIDR target).
func withinTarget(rule, target string) bool {
	if strings.HasPrefix(rule, "re:") {
		return false // what an expression matches cannot be bounded here
	}
	if _, block, err := net.ParseCIDR(target); err == nil {
		if ip := net.ParseIP(rule); ip != nil {
			return block.Contains(ip)
		}
		ip, n, err := net.ParseCIDR(rule)
		if err != nil {
			return false
		}
		ours, _ := block.Mask.Size()
		theirs, _ := n.Mask.Size()
		return block.Contains(ip) && theirs >= ours
	}
	host := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(rule), "*."), ".")
	return host == target || strings.HasSuffix(host, "."+target)
}

func rateText(r float64) []string {
	if r == 0 {
		return []string{"no limit"}
	}
	return []string{strconv.FormatFloat(r, 'f', -1, 64)}
}

func headerKey(h string) string {
	name, _, _ := strings.Cut(h, ":")
	return strings.ToLower(strings.TrimSpace(name))
}

// ValidatePatch checks each value of p with the validators a launch uses,
// applies what passes to base and previews the result. Refused values are
// reported per field and left out. base itself must preview.
func (c *Catalog) ValidatePatch(base Request, p Patch) (PatchResult, error) {
	res := PatchResult{Changes: []Change{}, Errors: []FieldError{}}
	if _, err := c.Preview(base); err != nil {
		return res, fmt.Errorf("fill in a valid target and stages first: %w", err)
	}
	sel, err := c.resolve(base)
	if err != nil {
		return res, err
	}
	before := base.Options
	next := base
	next.Stages = slices.Clone(base.Stages)
	reject := func(field, message string) {
		res.Errors = append(res.Errors, FieldError{Field: field, Message: message})
	}
	add := func(ch Change) {
		if ch.Before == nil {
			ch.Before = []string{}
		}
		res.Changes = append(res.Changes, ch)
	}
	rules := func(field string, list []string) []string {
		var out []string
		for i, r := range list[:min(len(list), maxRules)] {
			r = strings.TrimSpace(r)
			if err := ValidateScopeRule(r); err != nil {
				reject(fmt.Sprintf("%s[%d]", field, i), fmt.Sprintf("%q: %v", clip(textsafe.OneLine(r), maxTitleBytes), err))
				continue
			}
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
		if len(list) > maxRules {
			reject(field, fmt.Sprintf("only the first %d rules are read", maxRules))
		}
		return out
	}

	if name := strings.TrimSpace(p.Program); name != "" && name != strings.TrimSpace(before.Client) {
		if hasControl(name) || len(name) > maxTitleBytes {
			reject(FieldProgram, "the program name must be one short line")
		} else {
			next.Options.Client = name
			add(Change{Field: FieldProgram, Label: "Client", Before: []string{before.Client}, After: []string{name}})
		}
	}

	oldAllow, _ := cleanList("scope allow rule", before.ScopeAllow)
	if allow := rules(FieldScopeAllow, p.ScopeAllow); len(allow) > 0 && !slices.Equal(allow, oldAllow) {
		var wider []string
		for _, r := range allow {
			// A list the user wrote may be narrower than the target, so
			// anything new beside it widens the scope.
			if !slices.Contains(oldAllow, r) && (len(oldAllow) > 0 || !withinTarget(r, sel.opts.Target)) {
				wider = append(wider, r)
			}
		}
		next.Options.ScopeAllow = allow
		ch := Change{Field: FieldScopeAllow, Label: "Scope allow", Before: oldAllow, After: allow, Raises: len(wider) > 0}
		if ch.Raises {
			ch.Why = "widens the scope: " + clip(textsafe.OneLine(strings.Join(wider, ", ")), maxTitleBytes)
		}
		add(ch)
	}

	oldDeny, _ := cleanList("scope deny rule", before.ScopeDeny)
	deny := slices.Clone(oldDeny)
	for _, r := range rules(FieldScopeDeny, p.ScopeDeny) {
		if !slices.Contains(deny, r) {
			deny = append(deny, r)
		}
	}
	if len(deny) > len(oldDeny) {
		next.Options.ScopeDeny = deny
		add(Change{Field: FieldScopeDeny, Label: "Scope deny", Before: oldDeny, After: deny})
	}

	oldHeaders, err := cleanHeaders(before.Headers)
	if err != nil {
		return res, err
	}
	headers := slices.Clone(oldHeaders)
	for i, h := range p.Headers {
		clean, err := cleanHeaders([]string{h})
		if err != nil {
			reject(fmt.Sprintf("%s[%d]", FieldHeaders, i), err.Error())
			continue
		}
		if len(clean) == 0 {
			continue
		}
		if at := slices.IndexFunc(headers, func(x string) bool { return headerKey(x) == headerKey(clean[0]) }); at >= 0 {
			headers[at] = clean[0]
		} else {
			headers = append(headers, clean[0])
		}
	}
	if !slices.Equal(headers, oldHeaders) {
		next.Options.Headers = headers
		add(Change{Field: FieldHeaders, Label: "Headers", Before: oldHeaders, After: headers})
	}

	if r := p.RateLimit; r != 0 && r != before.RateLimit {
		if err := engine.CheckRateLimit(r); err != nil {
			reject(FieldRateLimit, err.Error())
		} else {
			next.Options.RateLimit = r
			ch := Change{Field: FieldRateLimit, Label: "Rate limit (req/s)", Before: rateText(before.RateLimit), After: rateText(r)}
			if before.RateLimit > 0 && r > before.RateLimit {
				ch.Raises, ch.Why = true, "sends requests faster"
			}
			add(ch)
		}
	}

	ceiling := before.Intensity
	if ceiling == "" {
		ceiling = tiers[len(tiers)-1]
	}
	if v := strings.TrimSpace(p.Intensity); v != "" && v != ceiling {
		if !slices.Contains(tiers, v) {
			reject(FieldIntensity, "must be "+strings.Join(tiers, ", "))
		} else {
			next.Options.Intensity = v
			ch := Change{Field: FieldIntensity, Label: "Intensity ceiling", Before: []string{ceiling}, After: []string{v}}
			if slices.Index(tiers, v) > slices.Index(tiers, ceiling) {
				ch.Raises, ch.Why = true, "lets more intrusive stages run"
			}
			add(ch)
		}
	}

	stages, err := c.Stages()
	if err != nil {
		return res, err
	}
	var skip, unknown []string
	for _, id := range p.SkipStages {
		if slices.ContainsFunc(stages, func(s Stage) bool { return s.ID == id }) {
			skip = append(skip, id)
		} else {
			unknown = append(unknown, clip(textsafe.OneLine(id), maxTitleBytes))
		}
	}
	if len(unknown) > 0 {
		reject(FieldStages, "unknown stages: "+strings.Join(unknown, ", "))
	}
	// Children and modifiers of a skipped stage go with it.
	for _, s := range stages {
		if s.Parent != "" && slices.Contains(skip, s.Parent) {
			skip = append(skip, s.ID)
		}
	}
	for _, m := range modifiers {
		if slices.Contains(skip, m.Parent) {
			skip = append(skip, m.ID)
		}
	}
	kept := slices.DeleteFunc(slices.Clone(next.Stages), func(id string) bool { return slices.Contains(skip, id) })
	switch {
	case len(kept) == len(next.Stages):
	case len(kept) == 0:
		reject(FieldStages, "this would turn every stage off")
	default:
		next.Stages = kept
		add(Change{Field: FieldStages, Label: "Stages", Before: slices.Clone(base.Stages), After: kept})
	}

	res.Request = next
	if res.Preview, err = c.Preview(next); err != nil {
		return res, fmt.Errorf("the patched request is not valid: %w", err)
	}
	return res, nil
}
