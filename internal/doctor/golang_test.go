package doctor

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

var goTools = []string{"subfinder", "dnsx", "nuclei", "katana", "ffuf", "headi"}

func TestWindowsRowsWithoutGoOfferIt(t *testing.T) {
	h, _, _ := winHost(t)
	h.noGo = true
	rows := rowsByName(t, h.Service)
	for _, name := range []string{"subfinder", "nuclei"} {
		r := rows[name]
		want := "https://github.com/projectdiscovery/" + name + "/releases"
		if r.Action != ActionInstallGo || !strings.Contains(r.Guidance, want) || !strings.Contains(r.Guidance, "agreements") {
			t.Errorf("%s = %+v", name, r)
		}
	}
	if r := rows["curl"]; r.Action != "" {
		t.Errorf("curl action = %q", r.Action)
	}
	for _, name := range goTools {
		if !windowsTools[name].goPkg {
			t.Errorf("%s is not a go tool", name)
		}
		// headi publishes no binaries.
		if got := goReleases[name] != ""; got != (name != "headi") {
			t.Errorf("%s release link = %q", name, goReleases[name])
		}
	}
	h.noGo = false
	if r := rowsByName(t, h.Service)["subfinder"]; r.Action != "" || strings.Contains(r.Guidance, "Install Go") {
		t.Errorf("with Go: %+v", r)
	}
}

func TestInstallWithoutGoInstallsGo(t *testing.T) {
	h, dirs, env := winHost(t)
	h.noGo = true
	var goBin string
	h.winget = func(id string) error {
		h.wingets = append(h.wingets, id)
		goBin = put(t, env["ProgramFiles"], "Go", "bin", "go.exe")
		return nil
	}
	if _, err := h.Install("subfinder"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.wingets, []string{"GoLang.Go"}) || len(h.setups) != 0 || !slices.Equal(dirs.dirs, []string{goBin}) {
		t.Fatalf("winget=%v setup=%v dirs=%v", h.wingets, h.setups, dirs.dirs)
	}
	// Go is now found, though not on the PATH the app started with.
	if r := rowsByName(t, h.Service)["subfinder"]; r.Action != "" {
		t.Fatalf("row after installing Go = %+v", r)
	}
	if _, err := h.Install("subfinder"); err != nil || len(h.setups) != 1 || len(h.wingets) != 1 {
		t.Fatalf("err=%v setups=%v wingets=%v", err, h.setups, h.wingets)
	}
}

// Go installed since the app started is put on the tool path before setup.
func TestInstallFindsGoOffPath(t *testing.T) {
	h, dirs, env := winHost(t)
	h.noGo = true
	goBin := put(t, env["ProgramFiles"], "Go", "bin", "go.exe")
	if _, err := h.Install("nuclei"); err != nil {
		t.Fatal(err)
	}
	if len(h.wingets) != 0 || len(h.setups) != 1 || !slices.Equal(dirs.dirs, []string{goBin}) {
		t.Fatalf("winget=%v setup=%v dirs=%v", h.wingets, h.setups, dirs.dirs)
	}
}

func TestInstallGoNotFoundAfterwards(t *testing.T) {
	h, _, _ := winHost(t)
	h.noGo = true
	if _, err := h.Install("subfinder"); err == nil || !strings.Contains(err.Error(), "restart") {
		t.Fatalf("err = %v", err)
	}
}

func TestInstallAllCoreInstallsGoFirst(t *testing.T) {
	h, _, env := winHost(t)
	h.noGo = true
	h.winget = func(id string) error {
		if id == "GoLang.Go" {
			if len(h.setups) != 0 {
				t.Error("setup ran before Go was installed")
			}
			put(t, env["ProgramFiles"], "Go", "bin", "go.exe")
		}
		h.wingets = append(h.wingets, id)
		return nil
	}
	if _, err := h.InstallAllCore(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.wingets, []string{"GoLang.Go", "cURL.cURL"}) || !slices.EqualFunc(h.setups, [][]string{{"--yes", "subfinder", "nuclei"}}, slices.Equal[[]string]) {
		t.Fatalf("winget=%v setup=%v", h.wingets, h.setups)
	}

	// Without Go the go tools are left out; the rest still install.
	h, _, _ = winHost(t)
	h.noGo = true
	h.winget = func(id string) error {
		h.wingets = append(h.wingets, id)
		if id == "GoLang.Go" {
			return errors.New("elevation refused")
		}
		return nil
	}
	_, err := h.InstallAllCore()
	if err == nil || !strings.Contains(err.Error(), "elevation refused") || len(h.setups) != 0 || !slices.Contains(h.wingets, "cURL.cURL") {
		t.Fatalf("err=%v setup=%v winget=%v", err, h.setups, h.wingets)
	}
}
