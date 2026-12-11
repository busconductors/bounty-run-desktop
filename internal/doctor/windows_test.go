package doctor

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/busconductors/bounty-run-desktop/internal/catalog"
)

const windowsJSON = `{"schema":1,"tools":[
 {"name":"subfinder","path":null,"required_by":["subs"],"optional":false,"install_hint":"go install github.com/x/subfinder@latest","status":"missing"},
 {"name":"nuclei","path":null,"required_by":["vuln"],"optional":false,"install_hint":"go install github.com/x/nuclei@latest","status":"missing"},
 {"name":"curl","path":null,"required_by":["param"],"optional":false,"install_hint":"sudo apt install curl","status":"missing"},
 {"name":"openssl","path":null,"required_by":["origin"],"optional":true,"install_hint":"sudo apt install openssl","status":"missing"},
 {"name":"whatweb","path":null,"required_by":["tech"],"optional":false,"install_hint":"sudo apt install whatweb","status":"missing"},
 {"name":"naabu","path":null,"required_by":["nmap"],"optional":true,"install_hint":"go install naabu (needs: sudo apt install libpcap-dev)","status":"missing"},
 {"name":"wafw00f","path":null,"required_by":["waf"],"optional":false,"install_hint":"sudo apt install wafw00f","status":"missing"},
 {"name":"smbclient","path":null,"required_by":["svcenum"],"optional":true,"install_hint":"sudo apt install smbclient","status":"missing"},
 {"name":"brand-new","path":null,"required_by":[],"optional":false,"install_hint":"sudo apt install brand-new","status":"missing"},
 {"name":"ffuf","path":"C:\\go\\bin\\ffuf.exe","required_by":["content"],"optional":false,"install_hint":"go install","status":"ok"}]}`

type windowsHost struct {
	*Service
	setups  [][]string
	wingets []string
	opened  []string
	noGo    bool
}

// onWindows is a Service that believes it runs on Windows, with pipx on PATH or not.
func onWindows(pipx bool) *windowsHost {
	h := &windowsHost{}
	cat := catalog.New(catalog.Config{Root: os.TempDir(), EngineBin: "/fake", Exec: func(_ string, args ...string) ([]byte, error) {
		if args[0] == "setup" {
			h.setups = append(h.setups, args[1:])
			return nil, nil
		}
		if args[1] == "stages" {
			return []byte(stagesJSON), nil
		}
		return []byte(windowsJSON), nil
	}})
	h.Service = New(cat)
	h.goos = "windows"
	h.getenv = func(string) string { return "" }
	h.lookPath = func(name string) (string, error) {
		if name == "pipx" && pipx {
			return `C:\pipx.exe`, nil
		}
		if name == "go" && !h.noGo {
			return `C:\go.exe`, nil
		}
		return "", errors.New("not found")
	}
	h.winget = func(id string) error { h.wingets = append(h.wingets, id); return nil }
	h.open = func(url string) error { h.opened = append(h.opened, url); return nil }
	return h
}

func rowsByName(t *testing.T, s *Service) map[string]Row {
	t.Helper()
	rep, err := s.Report()
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]Row{}
	for _, r := range rep.Rows {
		rows[r.Name] = r
	}
	return rows
}

func TestWindowsGuidanceNeverMentionsApt(t *testing.T) {
	for _, pipx := range []bool{true, false} {
		for name, r := range rowsByName(t, onWindows(pipx).Service) {
			if r.Status == StatusMissing && (r.Guidance == "" || strings.Contains(r.Guidance, "apt ") || strings.Contains(r.Guidance, "sudo")) {
				t.Errorf("pipx=%v %s guidance = %q", pipx, name, r.Guidance)
			}
		}
	}
}

func TestWindowsRowActions(t *testing.T) {
	rows := rowsByName(t, onWindows(false).Service)
	for name, want := range map[string]string{
		"subfinder": "", "curl": "", "openssl": "",
		"whatweb": ActionDownload, "naabu": ActionDownload, "wafw00f": ActionDownload,
		"smbclient": ActionNone, "brand-new": ActionNone,
	} {
		if got := rows[name].Action; got != want {
			t.Errorf("%s action = %q, want %q", name, got, want)
		}
	}
	if g := rows["curl"].Guidance; !strings.Contains(g, "winget install") || !strings.Contains(g, "cURL.cURL") {
		t.Errorf("curl guidance = %q, want the winget command", g)
	}
	if g := rows["whatweb"].Guidance; !strings.Contains(g, "https://") {
		t.Errorf("whatweb guidance = %q, want a link", g)
	}
	if got := rowsByName(t, onWindows(true).Service)["wafw00f"].Action; got != "" {
		t.Errorf("wafw00f with pipx action = %q, want install", got)
	}
}

func TestWindowsInstall(t *testing.T) {
	for _, tc := range []struct {
		name    string
		pipx    bool
		setups  [][]string
		wingets []string
		opened  []string
		wantErr bool
	}{
		{name: "subfinder", setups: [][]string{{"--yes", "subfinder"}}},
		{name: "wafw00f", pipx: true, setups: [][]string{{"--yes", "wafw00f"}}},
		// Without pipx the engine would fall back to apt.
		{name: "wafw00f", opened: []string{"https://pipx.pypa.io/stable/installation/"}},
		{name: "curl", wingets: []string{"cURL.cURL"}},
		// The engine's naabu install runs apt for libpcap-dev.
		{name: "naabu", opened: []string{"https://github.com/projectdiscovery/naabu/releases"}},
		{name: "smbclient", wantErr: true},
		{name: "brand-new", wantErr: true},
	} {
		h := onWindows(tc.pipx)
		_, err := h.Install(tc.name)
		if (err != nil) != tc.wantErr {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if !slices.EqualFunc(h.setups, tc.setups, slices.Equal[[]string]) || !slices.Equal(h.wingets, tc.wingets) || !slices.Equal(h.opened, tc.opened) {
			t.Errorf("%s pipx=%v: setup=%v winget=%v opened=%v", tc.name, tc.pipx, h.setups, h.wingets, h.opened)
		}
	}
}

// --all-core would make the engine run sudo apt, so the tools are named instead.
func TestWindowsInstallAllCoreNamesTools(t *testing.T) {
	h := onWindows(false)
	if _, err := h.InstallAllCore(); err != nil {
		t.Fatal(err)
	}
	if want := [][]string{{"--yes", "subfinder", "nuclei"}}; !slices.EqualFunc(h.setups, want, slices.Equal[[]string]) {
		t.Errorf("setup = %v, want %v", h.setups, want)
	}
	if !slices.Equal(h.wingets, []string{"cURL.cURL"}) {
		t.Errorf("winget = %v, want only the core cURL", h.wingets)
	}
	if len(h.opened) != 0 {
		t.Errorf("a bulk install must not open browser tabs: %v", h.opened)
	}
}

func TestWindowsInstallFailureStillRechecks(t *testing.T) {
	h := onWindows(false)
	h.winget = func(string) error { return errors.New("winget: no network") }
	rep, err := h.Install("curl")
	if err == nil || !strings.Contains(err.Error(), "no network") || len(rep.Rows) == 0 {
		t.Fatalf("err=%v rows=%d", err, len(rep.Rows))
	}
	rep, err = h.InstallAllCore()
	if err == nil || !strings.Contains(err.Error(), "no network") || len(rep.Rows) == 0 || len(h.setups) != 1 {
		t.Fatalf("one failure must not stop the rest: err=%v rows=%d setups=%v", err, len(rep.Rows), h.setups)
	}
}

func TestWindowsDownloadLinksAreHTTPS(t *testing.T) {
	for name, m := range windowsTools {
		if m.url != "" && !strings.HasPrefix(m.url, "https://") {
			t.Errorf("%s url = %q", name, m.url)
		}
	}
}

// --disable-interactivity cannot prompt, so an unaccepted agreement fails the
// install: the agreements are accepted up front.
func TestWingetArgs(t *testing.T) {
	want := []string{"install", "--exact", "--id", "cURL.cURL", "--source", "winget",
		"--accept-source-agreements", "--accept-package-agreements", "--disable-interactivity"}
	if got := wingetArgs("cURL.cURL"); !slices.Equal(got, want) {
		t.Errorf("args = %q, want %q", got, want)
	}
}

// A user clicking Install is told that it accepts agreements.
func TestWindowsWingetGuidanceDisclosesAgreements(t *testing.T) {
	if g := rowsByName(t, onWindows(false).Service)["curl"].Guidance; !strings.Contains(g, "accepts") || !strings.Contains(g, "agreements") {
		t.Errorf("curl guidance = %q", g)
	}
}

func TestWingetFailureKeepsTheReason(t *testing.T) {
	// winget redraws spinners and progress bars with carriage returns.
	out := "\r   - \r   \\ \r\r\nFound ISC Bind [ISC.Bind] Version 9.17\r\nDownloading https://example.test/bind.zip\r\n" +
		"  \u2588\u2588\u2588\u2592\u2592  1.00 MB / 2.00 MB\r  \u2588\u2588\u2588\u2588\u2588  2.00 MB / 2.00 MB\r\n" +
		"Installer failed with exit code: 1603\r\n\x1b[31mInstaller log is available at: C:\\log.txt\x1b[0m\r\n"
	got := wingetFailure(out)
	for _, want := range []string{"Found ISC Bind", "exit code: 1603", `Installer log is available at: C:\log.txt`} {
		if !strings.Contains(got, want) {
			t.Errorf("failure = %q, missing %q", got, want)
		}
	}
	for _, noise := range []string{"\r", "\x1b", "\u2588", " MB / ", "\n-\n"} {
		if strings.Contains(got, noise) {
			t.Errorf("failure = %q, has noise %q", got, noise)
		}
	}
	long := wingetFailure(strings.Repeat("line\n", 100) + "the end")
	if n := strings.Count(long, "\n") + 1; n > wingetTailLines || !strings.HasSuffix(long, "the end") {
		t.Errorf("tail has %d lines: %q", n, long)
	}
}

func TestWindowsUnavailableTools(t *testing.T) {
	h := onWindows(false)
	rep, err := h.Report()
	if err != nil {
		t.Fatal(err)
	}
	// Every other missing row of windowsJSON counts; smbclient does not.
	if rep.Missing != 8 {
		t.Errorf("missing = %d, want 8", rep.Missing)
	}
	rows := rowsByName(t, h.Service)
	if r := rows["smbclient"]; r.Status != StatusUnavailable || r.Action != ActionNone || !strings.Contains(r.Guidance, "Not available on Windows") {
		t.Errorf("smbclient = %+v", r)
	}
	// A tool this app does not know about is not declared unavailable.
	if r := rows["brand-new"]; r.Status != StatusMissing {
		t.Errorf("brand-new status = %q", r.Status)
	}
	for _, name := range []string{"ldapsearch", "showmount", "smbclient", "metis-autocheck"} {
		if !windowsUnavailable[name] {
			t.Errorf("%s is not marked unavailable", name)
		}
	}
}

func TestUnavailableIsWindowsOnly(t *testing.T) {
	h := onWindows(false)
	h.goos = "linux"
	if r := rowsByName(t, h.Service)["smbclient"]; r.Status != StatusMissing {
		t.Errorf("linux smbclient status = %q", r.Status)
	}
}
