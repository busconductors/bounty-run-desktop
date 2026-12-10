package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run/core/engine"
)

func baseRequest() Request {
	return Request{
		Options: engine.Options{Target: "ex.com", Intensity: "active", RateLimit: 10},
		Stages:  []string{"subs", "origin", "vuln", "tech"},
	}
}

func change(t *testing.T, res PatchResult, field string) Change {
	t.Helper()
	for _, c := range res.Changes {
		if c.Field == field {
			return c
		}
	}
	t.Fatalf("no change for %s in %+v", field, res.Changes)
	return Change{}
}

func TestScopeRuleGrammar(t *testing.T) {
	for _, ok := range []string{"ex.com", "API.Ex.com", "*.ex.com", "10.0.0.1", "10.0.0.0/24",
		`re:.*\.staging\.ex\.com`, `re:^https?://ex\.com/admin`} {
		if err := ValidateScopeRule(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "https://ex.com/x", "ex.com/admin", "ex.com:8443", "*.*.ex.com", "*ex.com",
		"re:", "re:([", "two words", "-x", "all subdomains", "*.com\n", "localhost"} {
		if err := ValidateScopeRule(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestValidatePatchAppliesAndDiffs(t *testing.T) {
	c, _ := newTestCatalog(t)
	res, err := c.ValidatePatch(baseRequest(), Patch{
		Program:    "Acme VDP",
		ScopeAllow: []string{"ex.com", "*.ex.com"},
		ScopeDeny:  []string{"blog.ex.com"},
		Headers:    []string{"X-Bug-Bounty: researcher"},
		RateLimit:  5,
		Intensity:  "passive",
		SkipStages: []string{"vuln"},
	})
	if err != nil || len(res.Errors) != 0 {
		t.Fatal(res.Errors, err)
	}
	for _, c := range res.Changes {
		if c.Raises {
			t.Errorf("%s flagged as a raise: %s", c.Field, c.Why)
		}
	}
	if got := change(t, res, "stages").After; !slices.Equal(got, []string{"subs", "origin", "tech"}) {
		t.Errorf("stages %q", got)
	}
	o := res.Request.Options
	if o.Client != "Acme VDP" || o.RateLimit != 5 || o.Intensity != "passive" ||
		!slices.Equal(o.ScopeDeny, []string{"blog.ex.com"}) || len(o.Headers) != 1 {
		t.Errorf("%+v", o)
	}
	// The patched request went through the ordinary preview; headers stay out of argv.
	argv := strings.Join(res.Preview.Argv, " ")
	if !strings.Contains(argv, "--scope-deny=blog.ex.com") || strings.Contains(argv, "researcher") {
		t.Errorf("argv %s", argv)
	}
}

func TestValidatePatchFlagsRaises(t *testing.T) {
	c, _ := newTestCatalog(t)
	for name, tc := range map[string]struct {
		field string
		patch Patch
	}{
		"intensity":       {"intensity", Patch{Intensity: "intrusive"}},
		"rate":            {"rateLimit", Patch{RateLimit: 50}},
		"outside target":  {"scopeAllow", Patch{ScopeAllow: []string{"*.ex.com", "other.net"}}},
		"regex":           {"scopeAllow", Patch{ScopeAllow: []string{"re:.*"}}},
		"suffix trickery": {"scopeAllow", Patch{ScopeAllow: []string{"evilex.com"}}},
	} {
		res, err := c.ValidatePatch(baseRequest(), tc.patch)
		if err != nil || len(res.Errors) != 0 {
			t.Fatal(name, res.Errors, err)
		}
		if got := change(t, res, tc.field); !got.Raises || got.Why == "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// Adding to a narrower list the user wrote widens it, even inside the target.
	base := baseRequest()
	base.Options.ScopeAllow = []string{"app.ex.com"}
	res, err := c.ValidatePatch(base, Patch{ScopeAllow: []string{"*.ex.com"}})
	if err != nil || !change(t, res, "scopeAllow").Raises {
		t.Fatal(res.Changes, err)
	}
}

func TestValidatePatchRejectsFieldByField(t *testing.T) {
	c, _ := newTestCatalog(t)
	res, err := c.ValidatePatch(baseRequest(), Patch{
		ScopeDeny:  []string{"ex.com/admin", "blog.ex.com"},
		Headers:    []string{"Bad Header Value-SECRET"},
		RateLimit:  5000,
		Intensity:  "maximum",
		SkipStages: []string{"nosuch"},
		Program:    "two\nlines",
	})
	if err != nil {
		t.Fatal(err)
	}
	var fields []string
	for _, e := range res.Errors {
		fields = append(fields, e.Field)
		if strings.Contains(e.Message, "SECRET") {
			t.Errorf("a header value is in the error: %s", e.Message)
		}
	}
	slices.Sort(fields)
	want := []string{"headers[0]", "intensity", "program", "rateLimit", "scopeDeny[0]", "stages"}
	if !slices.Equal(fields, want) {
		t.Fatalf("fields %q", fields)
	}
	// What was valid is kept.
	if len(res.Changes) != 1 || change(t, res, "scopeDeny").After[0] != "blog.ex.com" {
		t.Fatalf("%+v", res.Changes)
	}
}

func TestValidatePatchKeepsTheUsersRulesAndHeaders(t *testing.T) {
	c, _ := newTestCatalog(t)
	base := baseRequest()
	base.Options.ScopeDeny = []string{"mail.ex.com"}
	base.Options.Headers = []string{"Authorization: mine", "x-bug-bounty: old"}
	res, err := c.ValidatePatch(base, Patch{ScopeDeny: []string{"blog.ex.com"}, Headers: []string{"X-Bug-Bounty: new"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Request.Options.ScopeDeny, []string{"mail.ex.com", "blog.ex.com"}) ||
		!slices.Equal(res.Request.Options.Headers, []string{"Authorization: mine", "X-Bug-Bounty: new"}) {
		t.Fatalf("%+v", res.Request.Options)
	}
}

func TestValidatePatchCannotSkipEverythingOrPatchAnInvalidForm(t *testing.T) {
	c, _ := newTestCatalog(t)
	res, err := c.ValidatePatch(baseRequest(), Patch{SkipStages: []string{"subs", "origin", "vuln", "tech"}})
	if err != nil || len(res.Errors) != 1 || res.Errors[0].Field != "stages" || len(res.Changes) != 0 {
		t.Fatal(res.Errors, res.Changes, err)
	}
	bad := baseRequest()
	bad.Options.Target = "not a target"
	if _, err := c.ValidatePatch(bad, Patch{Program: "x"}); err == nil {
		t.Fatal("an invalid form was patched")
	}
}
