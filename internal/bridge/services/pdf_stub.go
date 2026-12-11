//go:build !(linux && cgo && !gtk3 && !android && !server && !purego) && !(windows && !server && !native_webview2loader)

package services

import "errors"

// platformRenderPDF is unavailable outside the Linux WebKitGTK and Windows
// WebView2 builds. It exists so the package builds everywhere;
// ExportPDF then reports PDF export is unsupported rather than failing to link.
func platformRenderPDF(htmlPath, pdfPath, theme string) error {
	return errors.New("PDF export is not supported on this platform")
}
