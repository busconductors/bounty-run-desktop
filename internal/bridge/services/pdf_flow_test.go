package services

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

type fakePage struct {
	calls  []string
	failOn string
}

func (f *fakePage) call(op, arg string) error {
	f.calls = append(f.calls, op+" "+arg)
	if op == f.failOn {
		return errors.New(op + " broke")
	}
	return nil
}

func (f *fakePage) Navigate(uri string) error    { return f.call("navigate", uri) }
func (f *fakePage) Eval(js string) error         { return f.call("eval", js) }
func (f *fakePage) PrintToPDF(path string) error { return f.call("print", path) }

func TestRenderPageLightLoadsThenPrints(t *testing.T) {
	p := &fakePage{}
	if err := renderPage(p, `C:\out\run\summary.html`, `C:\out\run\report.pdf`, "light"); err != nil {
		t.Fatal(err)
	}
	want := []string{"navigate file:///C:/out/run/summary.html", `print C:\out\run\report.pdf`}
	if !slices.Equal(p.calls, want) {
		t.Errorf("calls = %q, want %q", p.calls, want)
	}
}

func TestRenderPageDarkSetsThemeBeforePrinting(t *testing.T) {
	p := &fakePage{}
	if err := renderPage(p, `C:\r\summary.html`, `C:\r\report.pdf`, "dark"); err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 3 || p.calls[1] != "eval document.documentElement.dataset.pdfTheme = 'dark';" {
		t.Errorf("calls = %q, want navigate, dark override, print", p.calls)
	}
}

// A failed load must never print the browser's error page.
func TestRenderPageStopsAtLoadFailure(t *testing.T) {
	p := &fakePage{failOn: "navigate"}
	err := renderPage(p, `C:\r\summary.html`, `C:\r\report.pdf`, "light")
	if err == nil || !strings.Contains(err.Error(), "navigate broke") {
		t.Fatalf("err = %v, want the load error", err)
	}
	if len(p.calls) != 1 {
		t.Errorf("calls = %q, want nothing after the failed load", p.calls)
	}
}

// As on Linux, a failed theme override still yields the light PDF.
func TestRenderPagePrintsWhenDarkOverrideFails(t *testing.T) {
	p := &fakePage{failOn: "eval"}
	if err := renderPage(p, `C:\r\summary.html`, `C:\r\report.pdf`, "dark"); err != nil {
		t.Fatal(err)
	}
	if len(p.calls) != 3 {
		t.Errorf("calls = %q, want the print to happen", p.calls)
	}
}

func TestRenderPageReportsPrintFailure(t *testing.T) {
	err := renderPage(&fakePage{failOn: "print"}, `C:\r\summary.html`, `C:\r\report.pdf`, "light")
	if err == nil || !strings.Contains(err.Error(), "print broke") {
		t.Fatalf("err = %v, want the print error", err)
	}
}

func TestFileURI(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Users\a b\run\summary.html`: "file:///C:/Users/a%20b/run/summary.html",
		`D:\o#1\50%\q?\summary.html`:    "file:///D:/o%231/50%25/q%3F/summary.html",
		`\\nas\share\run\summary.html`:  "file://nas/share/run/summary.html",
	} {
		if got := fileURI(in); got != want {
			t.Errorf("fileURI(%q) = %q, want %q", in, got, want)
		}
	}
}
