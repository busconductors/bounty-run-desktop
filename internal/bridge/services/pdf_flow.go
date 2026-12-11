package services

import (
	"fmt"
	"net/url"
	"strings"
)

// The render sequence of the WebView2 backend (pdf_windows.go), kept free of COM
// so it builds and is tested on every platform.

// darkPrintJS turns on the report's dark print treatment, as pdf_webkit.go does.
const darkPrintJS = "document.documentElement.dataset.pdfTheme = 'dark';"

// pdfPage is an offscreen browser page. Each call returns once the browser has
// finished the operation.
type pdfPage interface {
	Navigate(uri string) error
	Eval(js string) error
	PrintToPDF(path string) error
}

// renderPage loads htmlPath, a Windows path, into p and prints it to pdfPath.
func renderPage(p pdfPage, htmlPath, pdfPath, theme string) error {
	if err := p.Navigate(fileURI(htmlPath)); err != nil {
		return fmt.Errorf("load report: %w", err)
	}
	if theme == "dark" {
		_ = p.Eval(darkPrintJS) // the light theme is still valid output
	}
	if err := p.PrintToPDF(pdfPath); err != nil {
		return fmt.Errorf("print report: %w", err)
	}
	return nil
}

// fileURI turns an absolute Windows path, drive or UNC, into a file URI.
func fileURI(path string) string {
	p := strings.ReplaceAll(path, `\`, "/")
	u := url.URL{Scheme: "file", Path: "/" + p}
	if share, ok := strings.CutPrefix(p, "//"); ok {
		host, rest, _ := strings.Cut(share, "/")
		u.Host, u.Path = host, "/"+rest
	}
	return u.String()
}
