package doctor

// Windows install methods. The engine's setup installs most tools with
// `sudo apt install`, so on Windows only the tools it installs with go or pipx
// are left to it; the rest go through winget or a download page here.

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/busconductors/bounty-run-desktop/internal/catalog"
	"github.com/busconductors/bounty-run/core/textsafe"
)

// Row actions. The empty action is an install the app can run.
const (
	// ActionDownload: Install opens the tool's download page.
	ActionDownload = "download"
	// ActionInstallGo: Install installs Go, which the tool needs first.
	ActionInstallGo = "install_go"
	// ActionNone: there is nothing to offer on this system.
	ActionNone = "none"
)

// windowsMethod is how one tool is installed on Windows; one field is set.
type windowsMethod struct {
	goPkg  bool   // the engine's setup runs `go install`
	pipx   bool   // the engine's setup runs `pipx install`, when pipx is there
	winget string // winget package id
	url    string // download page
}

// goMethod installs the Go toolchain.
var goMethod = windowsMethod{winget: "GoLang.Go"}

// goReleases are the Go tools' prebuilt binaries; headi publishes none.
var goReleases = map[string]string{
	"subfinder": "https://github.com/projectdiscovery/subfinder/releases",
	"dnsx":      "https://github.com/projectdiscovery/dnsx/releases",
	"nuclei":    "https://github.com/projectdiscovery/nuclei/releases",
	"katana":    "https://github.com/projectdiscovery/katana/releases",
	"ffuf":      "https://github.com/ffuf/ffuf/releases",
}

const pipxURL = "https://pipx.pypa.io/stable/installation/"

// windowsTools covers the engine's tools by name. A tool that is not listed
// gets no Install button: the engine might reach for apt.
var windowsTools = map[string]windowsMethod{
	"subfinder": {goPkg: true},
	"dnsx":      {goPkg: true},
	"nuclei":    {goPkg: true},
	"katana":    {goPkg: true},
	"ffuf":      {goPkg: true},
	"headi":     {goPkg: true},
	"wafw00f":   {pipx: true},
	"sslyze":    {pipx: true},
	"amass":     {winget: "OWASP.Amass"},
	"curl":      {winget: "cURL.cURL"},
	"dig":       {winget: "ISC.Bind"},
	"openssl":   {winget: "ShiningLight.OpenSSL.Light"},
	// The engine's naabu install first runs apt for libpcap; Windows needs Npcap.
	"naabu":     {url: "https://github.com/projectdiscovery/naabu/releases"},
	"nmap":      {url: "https://nmap.org/download.html"},
	"chromium":  {url: "https://www.chromium.org/getting-involved/download-chromium/"},
	"findomain": {url: "https://github.com/Findomain/Findomain/releases"},
	"nikto":     {url: "https://github.com/sullo/nikto"},
	"sqlmap":    {url: "https://sqlmap.org/"},
	"whatweb":   {url: "https://github.com/urbanadventurer/WhatWeb/wiki/Installation"},
}

// windowsUnavailable are the engine's tools with no Windows install method.
var windowsUnavailable = map[string]bool{
	"ldapsearch": true, "showmount": true, "smbclient": true, "metis-autocheck": true,
}

// method is the Windows method for name that can be used on this machine.
func (s *Service) method(name string) windowsMethod {
	m := windowsTools[name]
	if m.pipx {
		if _, err := s.lookPath("pipx"); err != nil {
			return windowsMethod{url: pipxURL}
		}
	}
	return m
}

// windowsRow replaces the engine's Linux install hint and sets the row's action.
func (s *Service) windowsRow(r *Row) {
	switch m := s.method(r.Name); {
	case m.goPkg:
		if _, ok := s.findGo(); ok {
			return // the engine's `go install` hint stands
		}
		r.Action = ActionInstallGo
		r.Guidance = "Needs Go, which is not installed. Install Go uses winget (" + goMethod.winget +
			") and accepts its agreements; Install all core does this too"
		if url := goReleases[r.Name]; url != "" {
			r.Guidance += ". Or download a prebuilt binary from " + url + " and add its folder in Settings → Tools"
		}
	case m.pipx:
		r.Guidance = "pipx install " + r.Name
	case m.winget != "":
		r.Guidance = "winget install --exact --id " + m.winget + " (Install accepts the package and source agreements) — if it still shows as missing, add its folder in Settings → Tools"
	case m.url == pipxURL:
		r.Action = ActionDownload
		r.Guidance = "Install pipx (" + m.url + "), then: pipx install " + r.Name
	case m.url != "":
		r.Action = ActionDownload
		r.Guidance = "Download from " + m.url + " and add it to PATH"
	default:
		r.Action = ActionNone
		r.Guidance = "No Windows install method; stages that need " + r.Name + " are limited"
	}
}

// installWindows installs one tool, or opens its download page.
func (s *Service) installWindows(name string) (Report, error) {
	var err error
	switch m := s.method(name); {
	case m.goPkg:
		// Without Go this installs only Go; the rows then offer the tools.
		dir, ok := s.findGo()
		if !ok {
			err = s.installGo()
		} else if err = s.useGo(dir); err == nil {
			err = s.finishInstall(name, m, s.src.Setup([]string{"--yes", name}))
		}
	case m.pipx:
		err = s.finishInstall(name, m, s.src.Setup([]string{"--yes", name}))
	case m.winget != "":
		err = s.finishInstall(name, m, s.winget(m.winget))
	case m.url != "":
		err = s.open(m.url)
	default:
		return Report{}, fmt.Errorf("no Windows install method for %q", name)
	}
	return s.recheckAfter(err)
}

// installAllCoreWindows installs the missing core tools that need no manual
// download. It names them: --all-core would have the engine run apt.
func (s *Service) installAllCoreWindows() (Report, error) {
	rep, err := s.Report()
	if err != nil {
		return Report{}, err
	}
	var engine, winget []string // tool names
	for _, r := range rep.Rows {
		if r.Optional || (r.Status != StatusMissing && r.Status != StatusError) {
			continue
		}
		switch m := s.method(r.Name); {
		case m.goPkg, m.pipx:
			engine = append(engine, r.Name)
		case m.winget != "":
			winget = append(winget, r.Name)
		}
	}
	var errs []error
	if slices.ContainsFunc(engine, s.isGoTool) {
		dir, ok := s.findGo()
		var goErr error
		if ok {
			goErr = s.useGo(dir)
		} else {
			goErr = s.installGo()
		}
		if goErr != nil {
			errs = append(errs, goErr)
			engine = slices.DeleteFunc(engine, s.isGoTool) // they would all fail
		}
	}
	if len(engine) > 0 {
		setupErr := s.src.Setup(slices.Concat([]string{"--yes"}, engine))
		var failed error // nil once every tool turns out to be installed
		for _, name := range engine {
			if err := s.finishInstall(name, s.method(name), setupErr); err != nil {
				failed = err
			}
		}
		errs = append(errs, failed)
	}
	for _, name := range winget {
		m := s.method(name)
		errs = append(errs, s.finishInstall(name, m, s.winget(m.winget)))
	}
	return s.recheckAfter(errors.Join(errs...))
}

func (s *Service) isGoTool(name string) bool { return s.method(name).goPkg }

// findGo reports whether Go is installed. dir is its folder when the app
// cannot yet find it by name: installed since the app started, say.
func (s *Service) findGo() (dir string, ok bool) {
	if _, err := s.lookPath("go"); err == nil {
		return "", true
	}
	if s.dirs == nil {
		return "", false
	}
	if slices.ContainsFunc(s.dirs.ToolDirs(), func(d string) bool { return isFile(filepath.Join(d, "go.exe")) }) {
		return "", true
	}
	dir = findExe("go.exe", s.installPatterns(goMethod))
	return dir, dir != ""
}

// useGo puts the folder findGo returned on the tool path, for the engine.
func (s *Service) useGo(dir string) error {
	if dir == "" {
		return nil
	}
	return s.addToolDir(dir)
}

// installGo installs Go and checks that it can then be found.
func (s *Service) installGo() error {
	if err := s.finishInstall("go", goMethod, s.winget(goMethod.winget)); err != nil {
		return err
	}
	if _, ok := s.findGo(); !ok {
		return errors.New("Go was installed but could not be found: restart Bounty Runner")
	}
	return nil
}

// wingetTimeout bounds one install, as the engine's own setup does.
const wingetTimeout = 15 * time.Minute

// wingetArgs installs exactly id from the community repository. The source and
// package agreements are accepted: with --disable-interactivity winget cannot
// ask, and fails instead. The row guidance tells the user.
func wingetArgs(id string) []string {
	return []string{"install", "--exact", "--id", id, "--source", "winget",
		"--accept-source-agreements", "--accept-package-agreements", "--disable-interactivity"}
}

func runWinget(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), wingetTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "winget", wingetArgs(id)...)
	catalog.HideConsole(cmd)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("winget is not available: install App Installer from the Microsoft Store")
	}
	return fmt.Errorf("winget install %s: %w:\n%s", id, err, wingetFailure(string(out)))
}

// wingetTailLines is how much of a failed install's output is shown.
const wingetTailLines = 12

// wingetProgress matches the lines winget only draws to show progress.
var wingetProgress = regexp.MustCompile(`^[-\\|/]$|[█▒]|^\d+%$`)

// wingetFailure is the end of winget's output, without its spinners, progress
// bars and escape sequences.
func wingetFailure(out string) string {
	var lines []string
	for _, l := range strings.FieldsFunc(out, func(r rune) bool { return r == '\r' || r == '\n' }) {
		if l = strings.TrimSpace(textsafe.OneLine(l)); l != "" && !wingetProgress.MatchString(l) {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines[max(0, len(lines)-wingetTailLines):], "\n")
}

// openURL opens one of the fixed download pages in the default browser.
func openURL(url string) error {
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
