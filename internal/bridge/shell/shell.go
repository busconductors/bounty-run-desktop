// Package shell owns the Wails application and its single frameless window.
// It is kept apart from package bridge so services can use bridge.Emitter
// without linking the native toolkit.
package shell

import (
	"errors"
	"io/fs"
	"log/slog"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/busconductors/bounty-run-desktop/internal/bridge"
	"github.com/busconductors/bounty-run-desktop/internal/reports"
)

const (
	appName      = "Bounty Runner"
	programName  = "bounty-runner"
	windowWidth  = 1280
	windowHeight = 800
	minWindowW   = 1024
	minWindowH   = 640

	// systemThemeChannel carries {dark: bool} when the OS theme changes.
	systemThemeChannel = "app:system-theme"
)

type rgb struct{ r, g, b uint8 }

var (
	darkBackground  = rgb{0x0f, 0x0f, 0x10} // --bg-1, dark
	lightBackground = rgb{0xf3, 0xf3, 0xf1} // --bg-1, light
)

// ErrInvalidTheme is returned for a window theme other than dark or light.
var ErrInvalidTheme = errors.New("window theme must be \"dark\" or \"light\"")

// backgroundFor picks the native window colour for a resolved theme.
func backgroundFor(resolved string) (rgb, error) {
	switch resolved {
	case "dark":
		return darkBackground, nil
	case "light":
		return lightBackground, nil
	}
	return rgb{}, ErrInvalidTheme
}

// detectDark runs a system-theme detector. A panic counts as dark, the app's
// home theme.
func detectDark(detect func() bool) (dark bool) {
	defer func() {
		if recover() != nil {
			dark = true
		}
	}()
	if detect == nil {
		return true
	}
	return detect()
}

// resolveTheme turns the startup setting into "dark" or "light". "system"
// asks detect; anything unknown is dark.
func resolveTheme(setting string, detect func() bool) string {
	switch setting {
	case "light":
		return "light"
	case "system":
		if !detectDark(detect) {
			return "light"
		}
	}
	return "dark"
}

// SystemThemePayload is the app:system-theme event payload.
type SystemThemePayload struct {
	Dark bool `json:"dark"`
}

// emitSystemTheme forwards an OS theme change to the frontend.
func emitSystemTheme(e bridge.Emitter, dark bool) {
	e.Emit(systemThemeChannel, SystemThemePayload{Dark: dark})
}

// Shell is a configured application that has not started yet.
type Shell struct {
	app    *application.App
	window *application.WebviewWindow
}

// New builds the application and its window around the given frontend assets.
// Requests under /reports/ are answered from the runs under runsRoot. theme is
// the saved app theme ("system", "dark" or "light"); it picks the window's
// native background. The platform layer only exists once Run starts, so
// "system" opens dark and is corrected when the application has started.
func New(assets fs.FS, runsRoot, theme string) *Shell {
	app := application.New(appOptions(assets, runsRoot))
	startup := resolveTheme(theme, nil)
	bg, _ := backgroundFor(startup)
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            appName,
		Width:            windowWidth,
		Height:           windowHeight,
		MinWidth:         minWindowW,
		MinHeight:        minWindowH,
		Frameless:        true,
		BackgroundColour: application.NewRGB(bg.r, bg.g, bg.b),
		URL:              "/",
	})
	sh := &Shell{app: app, window: window}
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if theme == "system" {
			_ = sh.SetWindowTheme(resolveTheme(theme, sh.SystemDark))
		}
	})
	app.Event.OnApplicationEvent(events.Common.ThemeChanged, func(e *application.ApplicationEvent) {
		emitSystemTheme(sh.Emitter(), e.Context().IsDarkMode())
	})
	return sh
}

// SystemDark reports whether the OS prefers a dark theme. A failed detection
// reads as dark.
func (s *Shell) SystemDark() bool {
	return detectDark(s.app.Env.IsDarkMode)
}

// SetWindowTheme sets the native window background for a resolved theme.
func (s *Shell) SetWindowTheme(resolved string) error {
	bg, err := backgroundFor(resolved)
	if err != nil {
		return err
	}
	s.window.SetBackgroundColour(application.NewRGB(bg.r, bg.g, bg.b))
	return nil
}

// appOptions configures the application. Wails logs every binding call's
// arguments at debug level, and launch requests carry the proxy and headers,
// so the system log never goes below info (and is discarded entirely in
// production builds).
func appOptions(assets fs.FS, runsRoot string) application.Options {
	handler := reports.Mount(reports.New(runsRoot), http.Handler(application.AssetFileServerFS(assets)))
	return application.Options{
		Name:     appName,
		Assets:   application.AssetOptions{Handler: handler},
		Linux:    application.LinuxOptions{ProgramName: programName},
		Windows:  application.WindowsOptions{WndClass: programName},
		LogLevel: slog.LevelInfo,
	}
}

// Emitter returns the event channel services use to reach the frontend.
func (s *Shell) Emitter() bridge.Emitter {
	return emitter{events: s.app.Event}
}

// Register binds services to the frontend. Call it before Run.
func (s *Shell) Register(services ...application.Service) {
	for _, svc := range services {
		s.app.RegisterService(svc)
	}
}

// Run blocks until the last window closes.
func (s *Shell) Run() error {
	return s.app.Run()
}

type eventSink interface {
	Emit(name string, data ...any) bool
}

type emitter struct {
	events eventSink
}

func (e emitter) Emit(channel string, payload any) {
	e.events.Emit(channel, payload)
}
