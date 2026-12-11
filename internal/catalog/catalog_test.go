package catalog

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/busconductors/bounty-run-desktop/internal/runs"
	"github.com/busconductors/bounty-run/core/engine"
)

// stagesJSON mirrors the shape of `bounty-run introspect stages`.
const stagesJSON = `{"schema":1,"stages":[
 {"id":"subs","num":1,"title":"SUBDOMAIN ENUMERATION","tier":"passive","caps":[],"opt_in":false,"parent":null},
 {"id":"origin","num":5,"title":"ORIGIN HUNTING","tier":"active","caps":[],"opt_in":false,"parent":null},
 {"id":"origin_deep","num":5,"title":"ORIGIN HUNTING","tier":"active","caps":[],"opt_in":false,"parent":"origin"},
 {"id":"nmap","num":6,"title":"PORT SCAN (NMAP)","tier":"intrusive","caps":[],"opt_in":true,"parent":null},
 {"id":"tls","num":9,"title":"TLS/SSL ANALYSIS (SSLYZE)","tier":"active","caps":[],"opt_in":true,"parent":null},
 {"id":"vuln","num":11,"title":"VULNERABILITY SCAN (NUCLEI)","tier":"active","caps":["oast"],"opt_in":false,"parent":null},
 {"id":"param","num":14,"title":"PARAMETER / SQLi SCAN","tier":"intrusive","caps":[],"opt_in":false,"parent":null},
 {"id":"tech","num":19,"title":"TECH DETECTION","tier":"active","caps":[],"opt_in":false,"parent":null}]}`

// doctorJSON mirrors `bounty-run introspect doctor`: whatweb (required by
// tech) and nmap, amass, dnsx (optional) are missing; shcheck carries no
// version string and must not count as missing.
const doctorJSON = `{"schema":1,"tools":[
 {"name":"subfinder","path":"/usr/bin/subfinder","version":"2.6.0","required_by":["subs"],"optional":false,"install_hint":"go install","status":"ok"},
 {"name":"amass","path":null,"version":null,"required_by":["subs"],"optional":true,"install_hint":"see amass","status":"missing"},
 {"name":"dnsx","path":null,"version":null,"required_by":["subs"],"optional":true,"install_hint":"go install","status":"missing"},
 {"name":"nmap","path":null,"version":null,"required_by":["nmap"],"optional":true,"install_hint":"sudo apt install nmap","status":"missing"},
 {"name":"whatweb","path":null,"version":null,"required_by":["tech"],"optional":false,"install_hint":"sudo apt install whatweb","status":"missing"},
 {"name":"shcheck","path":"/opt/shcheck.py","version":null,"required_by":["headers","tech"],"optional":false,"install_hint":"vendored","status":"unknown_version"}]}`

const versionJSON = `{"schema":1,"engine_version":"1.2.0","events_schema":1}`

// fakeEngine writes a Python bounty-run that answers introspect from the
// constants above and, for a scan, records its argv and environment in the run
// dir and emits run_start like runner/events.py. It never touches a network.
func fakeEngine(t *testing.T, stages string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake engine is a shebang script that reads /proc")
	}
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not available for the fake engine")
	}
	src := `#!` + py + ` -I
import json, os, sys, time
REPORTS = {"stages": ` + "r'''" + stages + "'''" + `, "doctor": ` + "r'''" + doctorJSON + "'''" + `,
           "version": ` + "r'''" + versionJSON + "'''" + `}
argv = sys.argv[1:]
if argv[:1] == ["introspect"]:
    sys.stdout.write(json.dumps(json.loads(REPORTS[argv[1]])) + "\n")
    sys.exit(0)
run_dir = argv[argv.index("-o") + 1]
ev_path = argv[argv.index("--events") + 1]
open(os.path.join(run_dir, "spawn.json"), "w").write(json.dumps({
    "argv": sys.argv,
    "env": sorted(k for k in os.environ if k.startswith("BOUNTY_RUN_"))}))
s = open("/proc/self/stat").read()
open(os.path.join(run_dir, "run.json"), "w").write(json.dumps({
    "pid": os.getpid(), "pgid": os.getpgrp(),
    "pid_start": int(s.rsplit(")", 1)[1].split()[19]),
    "target": argv[0], "flags": {}, "started": int(time.time() * 1000)}))
with open(ev_path, "a") as ev:
    for typ, kw in (("run_start", {"target": argv[0], "flags": {}, "stages": []}),
                    ("run_end", {"status": "ok", "totals": {}, "report": "", "summary": ""})):
        kw.update(v=1, t=int(time.time() * 1000), type=typ)
        ev.write(json.dumps(kw) + "\n")
`
	path := filepath.Join(t.TempDir(), "bounty-run")
	if err := os.WriteFile(path, []byte(src), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestCatalog(t *testing.T) (*Catalog, string) {
	t.Helper()
	bin := fakeEngine(t, stagesJSON)
	root := filepath.Join(t.TempDir(), "outputs")
	return New(Config{Root: root, EngineBin: bin}), bin
}

// req enables stages at the intrusive ceiling unless the test overrides it.
func req(target string, stages ...string) Request {
	return Request{Options: engine.Options{Target: target, Intensity: "intrusive"}, Stages: stages}
}

const (
	proxyWarning  = "Proxy set: nmap and DNS stay direct, tools that cannot use the proxy are skipped, no origin IP is scanned, and child tools can expose proxy credentials in the local process list."
	scopeWarning  = "--scope-allow set: it replaces the default target-plus-subdomains scope."
	unredactedMsg = "--evidence-unredacted set: stored evidence may contain secrets."
	missingPrefix = "Selected stage has a missing tool"
)

func TestStagesFromEngine(t *testing.T) {
	c, _ := newTestCatalog(t)
	stages, err := c.Stages()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range stages {
		ids = append(ids, s.ID)
	}
	want := []string{"subs", "origin", "origin_deep", "nmap", "tls", "vuln", "param", "tech"}
	if !slices.Equal(ids, want) {
		t.Fatalf("stage ids = %v, want %v", ids, want)
	}
	nmap := stages[3]
	if !nmap.OptIn || nmap.Tier != "intrusive" || nmap.Num != 6 || nmap.Title != "PORT SCAN (NMAP)" {
		t.Fatalf("nmap = %+v", nmap)
	}
	if stages[2].Parent != "origin" || stages[5].Caps[0] != "oast" {
		t.Fatalf("parent/caps not carried: %+v %+v", stages[2], stages[5])
	}
}

func TestStagesRejectMalformedReports(t *testing.T) {
	for name, report := range map[string]string{
		"schema":    `{"schema":2,"stages":[]}`,
		"empty":     `{"schema":1,"stages":[]}`,
		"bad id":    `{"schema":1,"stages":[{"id":"a b","num":1,"title":"X","tier":"active"}]}`,
		"bad tier":  `{"schema":1,"stages":[{"id":"a","num":1,"title":"X","tier":"loud"}]}`,
		"duplicate": `{"schema":1,"stages":[{"id":"a","num":1,"title":"X","tier":"active"},{"id":"a","num":2,"title":"Y","tier":"active"}]}`,
		"orphan":    `{"schema":1,"stages":[{"id":"a","num":1,"title":"X","tier":"active","parent":"zz"}]}`,
	} {
		c := New(Config{Root: t.TempDir(), EngineBin: fakeEngine(t, report)})
		if _, err := c.Stages(); err == nil {
			t.Errorf("%s: malformed stage report accepted", name)
		}
	}
}

func TestStagesUseInjectedCommand(t *testing.T) {
	var calls [][]string
	c := New(Config{Root: t.TempDir(), EngineBin: "/fake/bounty-run", Exec: func(bin string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{bin}, args...))
		return []byte(stagesJSON), nil
	}})
	if _, err := c.Stages(); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Stages(); err != nil { // cached
		t.Fatal(err)
	}
	if len(calls) != 1 || !slices.Equal(calls[0], []string{"/fake/bounty-run", "introspect", "stages"}) {
		t.Fatalf("engine calls = %v", calls)
	}
}

func TestDoctorUnknownVersionIsNotMissing(t *testing.T) {
	c, _ := newTestCatalog(t)
	d, err := c.Doctor()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Tools) != 6 {
		t.Fatalf("got %d tools", len(d.Tools))
	}
	if got := d.MissingByStage["tech"]; !slices.Equal(got, []string{"whatweb"}) {
		t.Fatalf("tech missing = %v, want [whatweb] (shcheck unknown_version is present)", got)
	}
	if _, ok := d.MissingByStage["headers"]; ok {
		t.Fatal("unknown_version shcheck reported as missing")
	}
	// An optional helper of a default stage (dnsx for subs) degrades
	// gracefully; an optional tool that is the opt-in stage's own tool does not.
	if got := d.MissingByStage["subs"]; len(got) != 0 {
		t.Fatalf("subs missing = %v, want none", got)
	}
	if got := d.MissingByStage["nmap"]; !slices.Equal(got, []string{"nmap"}) {
		t.Fatalf("nmap missing = %v", got)
	}
	if got := d.MissingByStage["amass"]; !slices.Equal(got, []string{"amass"}) {
		t.Fatalf("amass modifier missing = %v", got)
	}
}

func TestResolveStageSelection(t *testing.T) {
	c, _ := newTestCatalog(t)
	o, err := c.Resolve(req("Example.COM", "subs", "origin", "nmap", "nmap-full", "vuln"))
	if err != nil {
		t.Fatal(err)
	}
	if o.Target != "example.com" || !o.Nmap || !o.NmapFull || o.TLS || o.Amass {
		t.Fatalf("flags wrong: %+v", o)
	}
	if want := []string{"origin_deep", "param", "tech"}; !slices.Equal(o.Skip, want) {
		t.Fatalf("skip = %v, want %v", o.Skip, want)
	}

	// Stages above the ceiling are gated by the engine: neither flagged nor skipped.
	r := req("example.com", "subs", "nmap", "nmap-full", "tech")
	r.Options.Intensity = "active"
	o, err = c.Resolve(r)
	if err != nil {
		t.Fatal(err)
	}
	if o.Nmap || o.NmapFull || slices.Contains(o.Skip, "param") || slices.Contains(o.Skip, "nmap") {
		t.Fatalf("above-ceiling stages leaked into flags: %+v", o)
	}

	// Stage fields the client sends are replaced by the selection.
	r = req("example.com", "subs")
	r.Options.Headi, r.Options.Skip = true, []string{"subs"}
	if o, err = c.Resolve(r); err != nil || o.Headi || slices.Contains(o.Skip, "subs") {
		t.Fatalf("client stage fields not overridden: %+v %v", o, err)
	}
}

func TestResolveNoauthOptIn(t *testing.T) {
	const stages = `{"schema":1,"stages":[
 {"id":"subs","num":1,"title":"SUBDOMAIN ENUMERATION","tier":"passive","caps":[],"opt_in":false,"parent":null},
 {"id":"noauth","num":21,"title":"UNAUTH INTERFACE EXPOSURE","tier":"intrusive","caps":[],"opt_in":true,"parent":null}]}`
	bin := fakeEngine(t, stages)
	c := New(Config{Root: filepath.Join(t.TempDir(), "outputs"), EngineBin: bin})

	// Enabled: the opt-in flag is set and the stage is not skipped.
	o, err := c.Resolve(req("example.com", "subs", "noauth"))
	if err != nil {
		t.Fatal(err)
	}
	if !o.Noauth {
		t.Fatalf("noauth selected but o.Noauth = false: %+v", o)
	}
	if slices.Contains(o.Skip, "noauth") {
		t.Fatalf("noauth selected but was skipped: %v", o.Skip)
	}

	// Not enabled: the opt-in flag stays off, and (like every opt-in stage)
	// it is simply not turned on — not added to --skip.
	o, err = c.Resolve(req("example.com", "subs"))
	if err != nil {
		t.Fatal(err)
	}
	if o.Noauth {
		t.Fatalf("noauth not selected but o.Noauth = true")
	}
	if slices.Contains(o.Skip, "noauth") {
		t.Fatalf("un-selected opt-in noauth should not be in Skip: %v", o.Skip)
	}
}

func TestPreviewRejectsBadInput(t *testing.T) {
	c, _ := newTestCatalog(t)
	bad := map[string]func(*Request){
		"target":        func(r *Request) { r.Options.Target = "not a domain" },
		"intensity":     func(r *Request) { r.Options.Intensity = "loud" },
		"unknown stage": func(r *Request) { r.Stages = append(r.Stages, "warp") },
		"no stage":      func(r *Request) { r.Stages = nil },
		"rate +Inf":     func(r *Request) { r.Options.RateLimit = math.Inf(1) },
		"rate NaN":      func(r *Request) { r.Options.RateLimit = math.NaN() },
		"rate high":     func(r *Request) { r.Options.RateLimit = 5000 },
		"rate low":      func(r *Request) { r.Options.RateLimit = 0.01 },
		"proxy":         func(r *Request) { r.Options.Proxy = "ftp://x:1" },
		"header CRLF":   func(r *Request) { r.Options.Headers = []string{"X-A: 1\r\nX-B: 2"} },
		"header name":   func(r *Request) { r.Options.Headers = []string{"no colon"} },
		"scope newline": func(r *Request) { r.Options.ScopeAllow = []string{"a.com\nb.com"} },
		"client nl":     func(r *Request) { r.Options.Client = "Acme\nCorp" },
		"engagement nl": func(r *Request) { r.Options.Engagement = "Q1\rtest" },
		"prepared nl":   func(r *Request) { r.Options.PreparedBy = "a\x00b" },
		"team nl":       func(r *Request) { r.Options.Team = "x\ny" },
	}
	for name, mutate := range bad {
		r := req("example.com", "subs")
		mutate(&r)
		if _, err := c.Preview(r); err == nil {
			t.Errorf("%s: bad input previewed", name)
		}
		if _, err := c.Resolve(r); err == nil {
			t.Errorf("%s: bad input resolved", name)
		}
	}
}

func TestPreviewNeverContainsSecrets(t *testing.T) {
	c, _ := newTestCatalog(t)
	r := req("example.com", "subs", "tech")
	r.Options.Proxy = "http://user:proxysecret@127.0.0.1:8080"
	r.Options.Headers = []string{"Authorization: Bearer headersecret", "Cookie: sid=cookiesecret"}
	p, err := c.Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(p)
	for _, secret := range []string{"proxysecret", "headersecret", "cookiesecret", "Authorization", "Bearer", "127.0.0.1:8080"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("preview leaks %q: %s", secret, b)
		}
	}
	for _, name := range []string{engine.ProxyEnvVar, engine.HeadersEnvVar} {
		if !slices.Contains(p.EnvNames, name) {
			t.Fatalf("EnvNames %v lacks %s", p.EnvNames, name)
		}
	}
}

func TestPreviewWarningsForProxy(t *testing.T) {
	c, _ := newTestCatalog(t)
	p, err := c.Preview(req("example.com", "subs"))
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(p.Warnings, proxyWarning) {
		t.Fatal("proxy warning without a proxy")
	}
	r := req("example.com", "subs")
	r.Options.Proxy = "socks5h://127.0.0.1:9050"
	if p, err = c.Preview(r); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Warnings, proxyWarning) {
		t.Fatalf("warnings = %q, want the proxy warning", p.Warnings)
	}
}

func TestPreviewScopeForIPorCIDRTargetHasNoWildcard(t *testing.T) {
	c, _ := newTestCatalog(t)
	for _, target := range []string{"10.0.0.0/24", "10.0.0.5"} {
		p, err := c.Preview(req(target, "subs"))
		if err != nil {
			t.Fatalf("%s: %v", target, err)
		}
		if !p.Scope.Default || !slices.Equal(p.Scope.Allow, []string{target}) {
			t.Fatalf("%s: default scope = %+v, want Allow=[%q] with no wildcard", target, p.Scope, target)
		}
	}
}

func TestPreviewCIDRWithAllowPrivateReachesArgv(t *testing.T) {
	c, _ := newTestCatalog(t)
	r := req("10.0.0.0/30", "subs")
	r.Options.AllowPrivate = true
	p, err := c.Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	// End-to-end: the CIDR survives intact (not reduced to a host) and the
	// authorization flag is carried into the engine command (Argv[0] is the
	// engine binary, so the target is a later element).
	if !slices.Contains(p.Argv, "10.0.0.0/30") {
		t.Fatalf("Argv lacks the unchanged CIDR: %v", p.Argv)
	}
	if slices.Contains(p.Argv, "10.0.0.0") {
		t.Fatalf("Argv contains a stripped host: %v", p.Argv)
	}
	if !slices.Contains(p.Argv, "--allow-private") {
		t.Fatalf("Argv lacks --allow-private: %v", p.Argv)
	}
}

func TestPreviewWarnsScopeAllowReplaces(t *testing.T) {
	c, _ := newTestCatalog(t)
	p, err := c.Preview(req("Example.com", "subs"))
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(p.Warnings, scopeWarning) {
		t.Fatal("scope warning without --scope-allow")
	}
	if !p.Scope.Default || !slices.Equal(p.Scope.Allow, []string{"example.com", "*.example.com"}) {
		t.Fatalf("default scope = %+v", p.Scope)
	}
	r := req("example.com", "subs")
	r.Options.ScopeAllow = []string{" api.example.com ", "", "10.0.0.0/8"}
	r.Options.ScopeDeny = []string{"admin.example.com"}
	if p, err = c.Preview(r); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Warnings, scopeWarning) {
		t.Fatalf("warnings = %q, want the scope-allow warning", p.Warnings)
	}
	if p.Scope.Default || !slices.Equal(p.Scope.Allow, []string{"api.example.com", "10.0.0.0/8"}) ||
		!slices.Equal(p.Scope.Deny, []string{"admin.example.com"}) {
		t.Fatalf("effective scope = %+v", p.Scope)
	}
	if !slices.Contains(p.Argv, "--scope-allow=api.example.com") {
		t.Fatalf("argv lacks the trimmed rule: %v", p.Argv)
	}
}

func TestPreviewWarnsEvidenceUnredacted(t *testing.T) {
	c, _ := newTestCatalog(t)
	r := req("example.com", "subs")
	r.Options.EvidenceUnredacted = true
	p, err := c.Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(p.Warnings, unredactedMsg) {
		t.Fatalf("warnings = %q", p.Warnings)
	}
}

func TestPreviewWarnsMissingTool(t *testing.T) {
	c, _ := newTestCatalog(t)
	count := func(r Request) []string {
		t.Helper()
		p, err := c.Preview(r)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, w := range p.Warnings {
			if strings.HasPrefix(w, missingPrefix) {
				out = append(out, w)
			}
		}
		return out
	}
	if w := count(req("example.com", "subs", "origin")); len(w) != 0 {
		t.Fatalf("unexpected missing-tool warnings: %q", w)
	}
	w := count(req("example.com", "subs", "tech", "nmap", "amass"))
	if len(w) != 3 || !strings.Contains(strings.Join(w, "|"), "whatweb") {
		t.Fatalf("missing-tool warnings = %q, want tech, nmap and amass", w)
	}
	// nmap above the ceiling will not run, so its missing tool is moot.
	r := req("example.com", "subs", "nmap")
	r.Options.Intensity = "active"
	if w := count(r); len(w) != 0 {
		t.Fatalf("warned about a gated stage: %q", w)
	}
}

// TestPreviewEqualsSpawnedArgv launches the request through runs.Service and
// compares the engine's real argv with the preview. The only difference
// allowed is the run directory: the preview shows RunDirPlaceholder where
// StartRun substitutes the freshly made dir.
func TestPreviewEqualsSpawnedArgv(t *testing.T) {
	c, bin := newTestCatalog(t)
	svc, err := runs.New(runs.Config{Root: c.root, EngineBin: bin, Emitter: nopEmitter{}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(svc.Close)
	r := req("Example.com", "subs", "origin", "nmap", "nmap-full", "tech", "amass")
	r.Options.Proxy = "http://u:p@127.0.0.1:8080"
	r.Options.Headers = []string{"X-Test: 1"}
	r.Options.ScopeAllow = []string{"*.example.com"}
	r.Options.RateLimit = 2.5
	r.Options.EvidenceUnredacted = true
	r.Options.UserAgent = "-weird agent"

	p, err := c.Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	o, err := c.Resolve(r)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := svc.StartRun(o)
	if err != nil {
		t.Fatal(err)
	}
	var spawned struct {
		Argv []string
		Env  []string
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		b, err := os.ReadFile(filepath.Join(ref.Dir, "spawn.json"))
		if err == nil && json.Unmarshal(b, &spawned) == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("engine never recorded its argv")
		}
		time.Sleep(20 * time.Millisecond)
	}
	want := make([]string, len(p.Argv))
	for i, a := range p.Argv {
		want[i] = strings.ReplaceAll(a, p.RunDir, ref.Dir)
	}
	if p.RunDir != filepath.Join(c.root, "example.com", RunDirPlaceholder) {
		t.Fatalf("RunDir = %q", p.RunDir)
	}
	if !slices.Equal(spawned.Argv, want) {
		t.Fatalf("spawned argv differs from preview\nspawned: %q\npreview: %q", spawned.Argv, want)
	}
	if got := slices.Sorted(slices.Values(p.EnvNames)); !slices.Equal(got, spawned.Env) {
		t.Fatalf("EnvNames %v, engine saw %v", got, spawned.Env)
	}
}

type nopEmitter struct{}

func (nopEmitter) Emit(string, any) {}

func TestPreviewDedupesScopeRules(t *testing.T) {
	c, _ := newTestCatalog(t)
	r := req("example.com", "subs")
	r.Options.ScopeAllow = []string{"api.example.com", " api.example.com ", "b.example.com", "api.example.com"}
	r.Options.ScopeDeny = []string{"x.example.com", "x.example.com"}
	p, err := c.Preview(r)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Scope.Allow, []string{"api.example.com", "b.example.com"}) || !slices.Equal(p.Scope.Deny, []string{"x.example.com"}) {
		t.Fatalf("scope not deduped in order: %+v", p.Scope)
	}
	n := 0
	for _, a := range p.Argv {
		if a == "--scope-allow=api.example.com" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("argv has %d copies of the rule: %v", n, p.Argv)
	}
	o, err := c.Resolve(r) // what StartRun spawns: the same deduped rules
	if err != nil || !slices.Equal(o.ScopeAllow, p.Scope.Allow) || !slices.Equal(o.ScopeDeny, p.Scope.Deny) {
		t.Fatalf("Resolve %+v / %v differs from preview scope %+v", o, err, p.Scope)
	}
}

// hangingDoctor answers stages at once but never finishes `introspect
// doctor` until the test ends; it counts doctor runs.
func hangingDoctor(t *testing.T) (*Catalog, *atomic.Int32) {
	t.Helper()
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	var runs atomic.Int32
	return New(Config{Root: t.TempDir(), EngineBin: "/fake/bounty-run", Exec: func(_ string, args ...string) ([]byte, error) {
		switch args[1] {
		case "stages":
			return []byte(stagesJSON), nil
		case "doctor":
			runs.Add(1)
			<-release
			return nil, errors.New("killed")
		}
		return nil, errors.New("unexpected " + args[1])
	}}), &runs
}

func TestPreviewDoesNotWaitForHangingToolCheck(t *testing.T) {
	c, runs := hangingDoctor(t)
	for i := 0; i < 3; i++ {
		start := time.Now()
		p, err := c.Preview(req("example.com", "subs", "tech"))
		if err != nil {
			t.Fatal(err)
		}
		if d := time.Since(start); d > doctorPreviewWait+time.Second {
			t.Fatalf("preview %d took %s with a hanging tool check", i, d)
		}
		if !slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.HasPrefix(w, WarnToolsUnavailable) }) {
			t.Fatalf("preview %d: no tool-status warning in %q", i, p.Warnings)
		}
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("tool check ran %d times; want a single flight", n)
	}
}

func TestFailedToolCheckIsCachedBriefly(t *testing.T) {
	var runs atomic.Int32
	c := New(Config{Root: t.TempDir(), EngineBin: "/fake/bounty-run", Exec: func(_ string, args ...string) ([]byte, error) {
		if args[1] == "doctor" {
			runs.Add(1)
			return nil, errors.New("doctor broke")
		}
		return []byte(stagesJSON), nil
	}})
	for i := 0; i < 3; i++ {
		p, err := c.Preview(req("example.com", "subs"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.ContainsFunc(p.Warnings, func(w string) bool { return strings.Contains(w, "doctor broke") }) {
			t.Fatalf("warnings %q lack the tool-check failure", p.Warnings)
		}
	}
	if _, err := c.Doctor(); err == nil {
		t.Fatal("Doctor hid the cached failure")
	}
	if n := runs.Load(); n != 1 {
		t.Fatalf("failing tool check ran %d times within the retry window", n)
	}
	if _, err := c.RecheckDoctor(); err == nil || runs.Load() != 2 {
		t.Fatalf("RecheckDoctor did not rerun: err=%v runs=%d", err, runs.Load())
	}
}

// A recheck that arrives while a check is running must not return that
// check's (possibly stale) result: it reports a run started after the request.
func TestRecheckDoctorStartsFreshRunWhenOneIsInFlight(t *testing.T) {
	var calls atomic.Int32
	started := make(chan struct{})
	release := make(chan struct{})
	c := New(Config{Root: t.TempDir(), EngineBin: "/fake/bounty-run", Exec: func(_ string, args ...string) ([]byte, error) {
		if args[1] != "doctor" {
			return []byte(stagesJSON), nil
		}
		if calls.Add(1) == 1 {
			close(started)
			<-release
			return []byte(`{"schema":1,"tools":[{"name":"old","status":"ok"}]}`), nil
		}
		return []byte(`{"schema":1,"tools":[{"name":"new","status":"ok"}]}`), nil
	}})
	go c.Doctor()
	<-started
	got := make(chan Doctor, 1)
	go func() {
		d, _ := c.RecheckDoctor()
		got <- d
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case d := <-got:
		if len(d.Tools) != 1 || d.Tools[0].Name != "new" || calls.Load() != 2 {
			t.Fatalf("recheck returned %+v after %d runs; want the fresh run", d.Tools, calls.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("recheck did not finish")
	}
}

func TestBuildEngineEnvPrependsToolDirsAndStripsSecrets(t *testing.T) {
	environ := []string{"A=1", "PATH=/usr/bin:/bin", engine.ProxyEnvVar + "=x", engine.HeadersEnvVar + "=y"}
	env := buildEngineEnv(environ, []string{"/opt/a", "/opt/b"})
	want := "PATH=/opt/a:/opt/b:/usr/bin:/bin"
	if runtime.GOOS == "windows" {
		t.Skip()
	}
	if env[len(env)-1] != want {
		t.Fatalf("last env = %q, want %q", env[len(env)-1], want)
	}
	for _, e := range env {
		if strings.HasPrefix(e, engine.ProxyEnvVar) || strings.HasPrefix(e, engine.HeadersEnvVar) {
			t.Fatalf("secret kept: %s", e)
		}
	}
	if got := buildEngineEnv(environ, nil); slices.Contains(got, want) || len(got) != 2 {
		t.Fatalf("no tool dirs: %v", got)
	}
}

func TestDefaultExecPrependsToolDirsToPATH(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	bin := filepath.Join(t.TempDir(), "bounty-run")
	if err := os.WriteFile(bin, []byte("#!"+sh+"\nprintf '%s' \"$PATH\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	dirs := []string{t.TempDir(), t.TempDir()}
	t.Setenv("PATH", "/usr/bin:/bin")
	c := New(Config{Root: t.TempDir(), EngineBin: bin, ToolDirs: func() []string { return dirs }})
	out, err := c.exec(bin, "introspect", "version")
	if err != nil {
		t.Fatal(err)
	}
	if want := dirs[0] + ":" + dirs[1] + ":/usr/bin:/bin"; string(out) != want {
		t.Fatalf("engine PATH = %q, want %q", out, want)
	}
	c = New(Config{Root: t.TempDir(), EngineBin: bin})
	if out, _ := c.exec(bin); string(out) != "/usr/bin:/bin" {
		t.Fatalf("no tool dirs PATH = %q", out)
	}
}

func TestPreviewEnvNamesIncludePATHOnlyWithToolDirs(t *testing.T) {
	stub := func(_ string, args ...string) ([]byte, error) {
		if args[1] == "stages" {
			return []byte(stagesJSON), nil
		}
		return []byte(doctorJSON), nil
	}
	for _, tc := range []struct {
		dirs func() []string
		want bool
	}{{nil, false}, {func() []string { return []string{"/opt/tools"} }, true}} {
		c := New(Config{Root: t.TempDir(), EngineBin: "/fake/bounty-run", Exec: stub, ToolDirs: tc.dirs})
		p, err := c.Preview(req("example.com", "subs", "tech"))
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(p.EnvNames, "PATH"); got != tc.want {
			t.Errorf("PATH in EnvNames = %v, want %v (%v)", got, tc.want, p.EnvNames)
		}
	}
}

func TestInvalidateDoctorForcesFreshCheck(t *testing.T) {
	var n atomic.Int32
	c := New(Config{Root: t.TempDir(), EngineBin: "/fake/bounty-run", Exec: func(string, ...string) ([]byte, error) {
		n.Add(1)
		return []byte(doctorJSON), nil
	}})
	for range 2 {
		if _, err := c.Doctor(); err != nil {
			t.Fatal(err)
		}
	}
	first := n.Load()
	if first == 0 {
		t.Fatal("engine never called")
	}
	c.InvalidateDoctor()
	if _, err := c.Doctor(); err != nil || n.Load() != 2*first {
		t.Fatalf("after invalidate: calls = %d (one check = %d) err %v", n.Load(), first, err)
	}
}

func TestEnginePassesArgsToExec(t *testing.T) {
	var gotBin string
	var got []string
	c := New(Config{EngineBin: "/opt/engine", Exec: func(bin string, args ...string) ([]byte, error) {
		gotBin, got = bin, args
		return []byte("out"), nil
	}})
	out, err := c.Engine("report", "/r", "--json")
	if err != nil || string(out) != "out" || gotBin != "/opt/engine" || len(got) != 3 || got[0] != "report" {
		t.Fatalf("out=%q err=%v bin=%q args=%q", out, err, gotBin, got)
	}
}

// `track` must read the database the runs wrote, which is under the outputs root.
func TestEngineEnvNamesTheOutputsRootAsData(t *testing.T) {
	t.Setenv("BOUNTY_RUN_DATA", "/elsewhere")
	root := t.TempDir()
	env := New(Config{Root: root}).engineEnv()
	last := ""
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "BOUNTY_RUN_DATA="); ok {
			last = v // exec keeps the last duplicate
		}
	}
	if last != root {
		t.Fatalf("BOUNTY_RUN_DATA = %q, want %q", last, root)
	}
}

// Windows variable names ignore case and the usual spelling is "Path". Missing
// it would replace the engine's PATH with the tool directories alone.
func TestEngineEnvPathNameCase(t *testing.T) {
	old := goos
	t.Cleanup(func() { goos = old })
	dirs := []string{"/tools"}

	for _, c := range []struct{ goos, inherited, want string }{
		{"windows", "Path=/system", runs.PathEnv(dirs, "/system")},
		{"windows", "PATH=/system", runs.PathEnv(dirs, "/system")},
		{"linux", "Path=/system", runs.PathEnv(dirs, "")}, // a different variable
		{"linux", "PATH=/system", runs.PathEnv(dirs, "/system")},
	} {
		goos = c.goos
		env := buildEngineEnv([]string{c.inherited, "HOME=/h"}, dirs)
		if got := env[len(env)-1]; got != c.want {
			t.Errorf("%s with %q: added %q, want %q", c.goos, c.inherited, got, c.want)
		}
	}
}
