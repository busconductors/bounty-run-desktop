package reports

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestRegenerateRunsEngineReport(t *testing.T) {
	var got []string
	out, err := Regenerate(func(args ...string) ([]byte, error) {
		got = args
		return []byte(`{"ok": true, "outputs": ["/r/summary.html"]}`), nil
	}, "/root/ex.com/1")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"report", "/root/ex.com/1", "--json"}; !slices.Equal(got, want) {
		t.Fatalf("args = %q", got)
	}
	if !slices.Equal(out, []string{"/r/summary.html"}) {
		t.Fatalf("outputs = %q", out)
	}
}

func TestRegenerateErrors(t *testing.T) {
	for name, c := range map[string]struct {
		out  string
		err  error
		want string
	}{
		"engine fails": {err: errors.New("exit status 2: run predates report regeneration"), want: "predates"},
		"bad output":   {out: "boom", want: "unexpected output"},
		"not ok":       {out: `{"ok":false}`, want: "unexpected output"},
	} {
		_, err := Regenerate(func(...string) ([]byte, error) { return []byte(c.out), c.err }, "/r")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
