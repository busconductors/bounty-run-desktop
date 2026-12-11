package shell

import (
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"testing"
	"testing/fstest"
)

type recordingSink struct {
	name string
	data []any
}

func (r *recordingSink) Emit(name string, data ...any) bool {
	r.name, r.data = name, data
	return false
}

func TestEmitterForwardsChannelAndSinglePayload(t *testing.T) {
	for _, payload := range []any{map[string]int{"n": 1}, nil} {
		sink := &recordingSink{}
		emitter{events: sink}.Emit("run:event", payload)
		if sink.name != "run:event" || !reflect.DeepEqual(sink.data, []any{payload}) {
			t.Fatalf("got %q %#v, want one payload %#v", sink.name, sink.data, payload)
		}
	}
}

// Binding-call arguments (proxy, headers) are logged by Wails at debug level.
func TestSystemLogNeverDebug(t *testing.T) {
	opts := appOptions(fstest.MapFS{"index.html": {Data: []byte("x")}}, t.TempDir())
	if opts.Logger != nil || opts.LogLevel < slog.LevelInfo {
		t.Fatalf("logger %v level %v: binding arguments could be logged", opts.Logger, opts.LogLevel)
	}
}

type fakeEmitter struct {
	channel string
	payload any
}

func (f *fakeEmitter) Emit(channel string, payload any) { f.channel, f.payload = channel, payload }

func TestBackgroundFor(t *testing.T) {
	d, err := backgroundFor("dark")
	if err != nil || d != (rgb{0x0f, 0x0f, 0x10}) {
		t.Errorf("dark = %v %v", d, err)
	}
	l, err := backgroundFor("light")
	if err != nil || l != (rgb{0xf3, 0xf3, 0xf1}) {
		t.Errorf("light = %v %v", l, err)
	}
	for _, bad := range []string{"", "system", "Dark", "blue"} {
		if _, err := backgroundFor(bad); !errors.Is(err, ErrInvalidTheme) {
			t.Errorf("%q: err = %v", bad, err)
		}
	}
}

func TestResolveTheme(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	boom := func() bool { panic("no portal") }
	cases := []struct {
		setting string
		detect  func() bool
		want    string
	}{
		{"dark", no, "dark"}, {"light", yes, "light"}, {"", no, "dark"}, {"purple", no, "dark"},
		{"system", yes, "dark"}, {"system", no, "light"}, {"system", boom, "dark"}, {"system", nil, "dark"},
	}
	for _, c := range cases {
		if got := resolveTheme(c.setting, c.detect); got != c.want {
			t.Errorf("resolveTheme(%q) = %q, want %q", c.setting, got, c.want)
		}
	}
}

func TestEmitSystemThemeForwardsPayload(t *testing.T) {
	for _, dark := range []bool{true, false} {
		f := &fakeEmitter{}
		emitSystemTheme(f, dark)
		if f.channel != "app:system-theme" || f.payload != (SystemThemePayload{Dark: dark}) {
			t.Fatalf("got %q %#v", f.channel, f.payload)
		}
	}
	b, _ := json.Marshal(SystemThemePayload{Dark: true})
	if string(b) != `{"dark":true}` {
		t.Errorf("json = %s", b)
	}
}

// The window class is how Windows tools identify the app's window; without a
// name every Wails app shares the framework's default.
func TestWindowsWindowClass(t *testing.T) {
	opts := appOptions(fstest.MapFS{"index.html": {Data: []byte("x")}}, t.TempDir())
	if opts.Windows.WndClass != programName {
		t.Fatalf("window class = %q, want %q", opts.Windows.WndClass, programName)
	}
}
