package runs

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// goos selects the platform rules below; tests override it.
var goos = runtime.GOOS

// engineName is the engine executable's file name in every location searched.
func engineName() string {
	if goos == "windows" {
		return "bounty-run.exe"
	}
	return "bounty-run"
}

// ErrEngineNotFound means no engine binary exists in any searched location.
var ErrEngineNotFound = errors.New("bounty-run engine not found")

// OutputsRoot returns the directory runs are written under, creating it with
// mode 0700: $BOUNTY_OUTPUTS, else bounty-run/outputs under the platform's
// data directory ($XDG_DATA_HOME, by default ~/.local/share; on Windows
// %LOCALAPPDATA%). An existing root with looser permissions is tightened to
// 0700, since runs hold findings and evidence.
//
// Windows ignores the mode: access there comes from the folder's inherited
// ACL. The default is private to the user; a custom $BOUNTY_OUTPUTS is only
// as private as the folder it is in.
func OutputsRoot() (string, error) {
	root := os.Getenv("BOUNTY_OUTPUTS")
	if root == "" {
		data, err := dataDir()
		if err != nil {
			return "", fmt.Errorf("outputs root: %w", err)
		}
		root = filepath.Join(data, "bounty-run", "outputs")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("outputs root: %w", err)
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", fmt.Errorf("outputs root: %w", err)
	}
	fi, err := os.Stat(root)
	if err != nil {
		return "", fmt.Errorf("outputs root: %w", err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("outputs root %s is not a directory", root)
	}
	if fi.Mode().Perm() != 0o700 {
		if err := os.Chmod(root, 0o700); err != nil {
			return "", fmt.Errorf("outputs root: %w", err)
		}
	}
	return root, nil
}

// dataDir is the current user's data directory.
func dataDir() (string, error) {
	env, fallback := "XDG_DATA_HOME", []string{".local", "share"}
	if goos == "windows" {
		env, fallback = "LOCALAPPDATA", []string{"AppData", "Local"}
	}
	// A relative value is ignored, as the XDG spec requires.
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(append([]string{home}, fallback...)...), nil
}

// EngineBin locates the engine: $BOUNTY_ENGINE_DIR/bounty-run when that
// variable is set (an error if the file is missing, with no fallback), else
// the packaged locations beside this executable, else bounty-run on PATH.
func EngineBin() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		exe = ""
	}
	return resolveEngineBin(os.Getenv, exe, exec.LookPath)
}

func resolveEngineBin(getenv func(string) string, exe string, lookPath func(string) (string, error)) (string, error) {
	if d := getenv("BOUNTY_ENGINE_DIR"); d != "" {
		p := filepath.Join(d, engineName())
		if err := checkEngine(p); err != nil {
			return "", fmt.Errorf("BOUNTY_ENGINE_DIR: %w", err)
		}
		return p, nil
	}
	if exe != "" {
		dir := filepath.Dir(exe)
		for _, p := range []string{
			filepath.Join(dir, "engine", engineName()),
			filepath.Join(dir, "..", "lib", "bounty-run", "engine", engineName()),
		} {
			p = filepath.Clean(p)
			err := checkEngine(p)
			if err == nil {
				return p, nil
			}
			if !errors.Is(err, os.ErrNotExist) {
				return "", err // present but unusable: say so rather than run another engine
			}
		}
	}
	if p, err := lookPath(engineName()); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%w. %s", ErrEngineNotFound, engineHelp(exe))
}

// releasesURL is where the packaged app, engine included, is published.
const releasesURL = "https://github.com/busconductors/bounty-run-desktop/releases"

// engineHelp says where the engine is expected beside exe ("" if unknown) and
// how to get it there.
func engineHelp(exe string) string {
	pkg, extra := "the .deb or .AppImage", ""
	if goos == "windows" {
		pkg, extra = "the windows-amd64-installer.exe", ", with its _internal folder"
	}
	help := ""
	if exe != "" {
		dir := filepath.Dir(exe)
		where := filepath.Join(dir, "engine", engineName())
		if goos != "windows" {
			where += " or " + filepath.Join(filepath.Dir(dir), "lib", "bounty-run", "engine", engineName())
		}
		help = "Expected " + where + extra + ". "
	}
	return help + "Install Bounty Runner with " + pkg + " from " + releasesURL +
		" (the app executable alone has no engine), or set BOUNTY_ENGINE_DIR to a folder that holds " + engineName() + "."
}

// checkEngine reports whether p is an executable regular file. Windows files
// carry no execute bit, so there any regular file is accepted.
func checkEngine(p string) error {
	fi, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("engine %s is not a regular file", p)
	}
	if goos != "windows" && fi.Mode().Perm()&0o111 == 0 {
		return fmt.Errorf("engine %s is not executable", p)
	}
	return nil
}
