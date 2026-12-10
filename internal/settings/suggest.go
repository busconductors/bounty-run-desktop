package settings

import (
	"os"
	"path/filepath"
	"slices"
)

// SuggestedToolDirs lists the usual user tool directories that exist but are
// neither on PATH nor already in saved: $GOBIN, $GOPATH/bin (default
// ~/go/bin) and ~/.local/bin. getenv and home are injected for tests.
func SuggestedToolDirs(getenv func(string) string, home string, saved []string) []string {
	var cands []string
	if d := getenv("GOBIN"); d != "" {
		cands = append(cands, d)
	}
	gopath := getenv("GOPATH")
	if gopath == "" && home != "" {
		gopath = filepath.Join(home, "go")
	}
	if gopath != "" {
		cands = append(cands, filepath.Join(gopath, "bin"))
	}
	if home != "" {
		cands = append(cands, filepath.Join(home, ".local", "bin"))
	}
	var onPath []string
	for _, p := range filepath.SplitList(getenv("PATH")) {
		onPath = append(onPath, filepath.Clean(p))
	}
	out := []string{}
	for _, c := range cands {
		if !filepath.IsAbs(c) {
			continue
		}
		c = filepath.Clean(c)
		if slices.Contains(out, c) || slices.Contains(onPath, c) {
			continue
		}
		if slices.ContainsFunc(saved, func(s string) bool { return filepath.Clean(s) == c }) {
			continue
		}
		if fi, err := os.Stat(c); err != nil || !fi.IsDir() {
			continue
		}
		out = append(out, c)
	}
	return out
}
