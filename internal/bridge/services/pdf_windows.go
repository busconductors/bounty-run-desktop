//go:build windows && !server && !native_webview2loader

package services

// WebView2 print-to-PDF. The report is loaded into its own hidden WebView2, on
// its own COM thread, with no bindings to the app, and printed with
// ICoreWebView2_7::PrintToPdf.
//
// go-webview2 supplies the runtime loader and the COM callback bridge. Its
// generated interface bindings are not used: they pass BOOL and HWND arguments
// by pointer and drop the inherited vtable slots of derived interfaces. The slot
// numbers and IIDs below are from WebView2.h (SDK 1.0.4370.26).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// pdfRenderTimeout bounds a whole render so a stuck load or print can never
// hang the UI call.
const pdfRenderTimeout = 60 * time.Second

// Vtable slots.
const (
	slotQueryInterface = 0
	slotRelease        = 2

	slotEnvCreateController = 3  // ICoreWebView2Environment
	slotEnvCreatePrintSet   = 14 // ICoreWebView2Environment6
	slotControllerClose     = 24 // ICoreWebView2Controller
	slotControllerWebView   = 25
	slotViewGetSettings     = 3 // ICoreWebView2
	slotViewNavigate        = 5
	slotViewAddNavCompleted = 15
	slotViewExecuteScript   = 29
	slotViewPrintToPdf      = 80 // ICoreWebView2_7
	slotSetWebMessage       = 6  // ICoreWebView2Settings
	slotSetScriptDialogs    = 8
	slotSetHostObjects      = 16
	slotNavIsSuccess        = 3  // ICoreWebView2NavigationCompletedEventArgs
	slotSetPrintBackgrounds = 20 // ICoreWebView2PrintSettings
)

var (
	iidView7 = windows.GUID{Data1: 0x79c24d83, Data2: 0x09a3, Data3: 0x45ae, Data4: [8]byte{0x94, 0x18, 0x48, 0x7f, 0x32, 0xa5, 0x87, 0x40}}
	iidEnv6  = windows.GUID{Data1: 0xe59ee362, Data2: 0xacbd, Data3: 0x4857, Data4: [8]byte{0x9a, 0x8e, 0xd3, 0x64, 0x4d, 0x94, 0x59, 0xa9}}
)

// comObject is a COM interface pointer owned by WebView2.
type comObject struct{ vtbl *[128]uintptr }

// call invokes the method in slot and turns a failed HRESULT into an error.
//
//go:uintptrescapes
func (o *comObject) call(slot int, args ...uintptr) error {
	hr, _, _ := syscall.SyscallN(o.vtbl[slot], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return hresult(hr)
}

func (o *comObject) addRef() { _, _, _ = syscall.SyscallN(o.vtbl[1], uintptr(unsafe.Pointer(o))) }
func (o *comObject) release() {
	_, _, _ = syscall.SyscallN(o.vtbl[slotRelease], uintptr(unsafe.Pointer(o)))
}

func hresult(hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("HRESULT 0x%08X", uint32(hr))
	}
	return nil
}

// The completion handlers WebView2 calls back on the render thread.
type controllerHandler interface {
	combridge.IUnknown
	controllerCompleted(hr uintptr, controller *comObject)
}

type navigationHandler interface {
	combridge.IUnknown
	navigationCompleted(args *comObject)
}

type scriptHandler interface {
	combridge.IUnknown
	scriptCompleted(hr uintptr)
}

type printHandler interface {
	combridge.IUnknown
	printCompleted(hr uintptr, ok bool)
}

func init() {
	combridge.RegisterVTable[combridge.IUnknown, controllerHandler]("{6c4819f3-c9b7-4260-8127-c9f5bde7f68c}",
		func(this, hr uintptr, controller *comObject) uintptr {
			combridge.Resolve[controllerHandler](this).controllerCompleted(hr, controller)
			return 0
		})
	combridge.RegisterVTable[combridge.IUnknown, navigationHandler]("{d33a35bf-1c49-4f98-93ab-006e0533fe1c}",
		func(this, _ uintptr, args *comObject) uintptr {
			combridge.Resolve[navigationHandler](this).navigationCompleted(args)
			return 0
		})
	combridge.RegisterVTable[combridge.IUnknown, scriptHandler]("{49511172-cc67-4bca-9923-137112f4c4cc}",
		func(this, hr, _ uintptr) uintptr {
			combridge.Resolve[scriptHandler](this).scriptCompleted(hr)
			return 0
		})
	combridge.RegisterVTable[combridge.IUnknown, printHandler]("{ccf1ef04-fd8e-4d5f-b2de-0983e41b8c36}",
		func(this, hr, ok uintptr) uintptr {
			combridge.Resolve[printHandler](this).printCompleted(hr, int32(ok) != 0)
			return 0
		})
}

// pending is one asynchronous operation. It implements every handler interface,
// and is only touched on the render thread.
type pending struct {
	done bool
	err  error
	obj  *comObject // the environment or controller created
}

func (p *pending) finish(err error) { p.err, p.done = err, true }

// keep takes a reference on an object WebView2 releases after the callback.
func (p *pending) keep(hr uintptr, obj *comObject) {
	err := hresult(hr)
	if err == nil && obj == nil {
		err = errors.New("nothing was created")
	}
	if err == nil {
		obj.addRef()
		p.obj = obj
	}
	p.finish(err)
}

func (p *pending) EnvironmentCompleted(hr webviewloader.HRESULT, env *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	p.keep(uintptr(hr), (*comObject)(unsafe.Pointer(env)))
	return 0
}

func (p *pending) controllerCompleted(hr uintptr, controller *comObject) { p.keep(hr, controller) }

func (p *pending) navigationCompleted(args *comObject) {
	if p.done {
		return // only the report's own load counts
	}
	var ok int32
	err := args.call(slotNavIsSuccess, uintptr(unsafe.Pointer(&ok)))
	if err == nil && ok == 0 {
		err = errors.New("the report did not load")
	}
	p.finish(err)
}

func (p *pending) scriptCompleted(hr uintptr) { p.finish(hresult(hr)) }

func (p *pending) printCompleted(hr uintptr, ok bool) {
	err := hresult(hr)
	if err == nil && !ok {
		err = errors.New("WebView2 could not write the PDF")
	}
	p.finish(err)
}

var (
	user32                          = windows.NewLazySystemDLL("user32.dll")
	procCreateWindowEx              = user32.NewProc("CreateWindowExW")
	procDestroyWindow               = user32.NewProc("DestroyWindow")
	procPeekMessage                 = user32.NewProc("PeekMessageW")
	procTranslateMessage            = user32.NewProc("TranslateMessage")
	procDispatchMessage             = user32.NewProc("DispatchMessageW")
	procMsgWaitForMultipleObjectsEx = user32.NewProc("MsgWaitForMultipleObjectsEx")
)

type winMsg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	x, y    int32
}

// webView is the pdfPage backed by a hidden WebView2.
type webView struct {
	view     *comObject
	settings *comObject // ICoreWebView2PrintSettings
	nav      *pending
	deadline time.Time
}

// wait dispatches this thread's messages, which deliver the callbacks, until p
// finishes or the render deadline passes.
func (w *webView) wait(p *pending) error {
	const pmRemove, qsAllInput, mwmoInputAvailable = 0x1, 0x4FF, 0x4
	var m winMsg
	for !p.done {
		if time.Now().After(w.deadline) {
			return errors.New("timed out")
		}
		if got, _, _ := procPeekMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, pmRemove); got != 0 {
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
			_, _, _ = procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
			continue
		}
		_, _, _ = procMsgWaitForMultipleObjectsEx.Call(0, 0, 100, qsAllInput, mwmoInputAvailable)
	}
	return p.err
}

func (w *webView) Navigate(uri string) error {
	u, err := windows.UTF16PtrFromString(uri)
	if err != nil {
		return err
	}
	if err := w.view.call(slotViewNavigate, uintptr(unsafe.Pointer(u))); err != nil {
		return err
	}
	return w.wait(w.nav)
}

func (w *webView) Eval(js string) error {
	s, err := windows.UTF16PtrFromString(js)
	if err != nil {
		return err
	}
	p := &pending{}
	h := combridge.New[scriptHandler](p)
	defer h.Close()
	if err := w.view.call(slotViewExecuteScript, uintptr(unsafe.Pointer(s)), h.Ref()); err != nil {
		return err
	}
	return w.wait(p)
}

func (w *webView) PrintToPDF(path string) error {
	s, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	var view7 *comObject
	if err := w.view.call(slotQueryInterface, uintptr(unsafe.Pointer(&iidView7)), uintptr(unsafe.Pointer(&view7))); err != nil {
		return fmt.Errorf("the WebView2 runtime is too old to print: %w", err)
	}
	defer view7.release()
	p := &pending{}
	h := combridge.New[printHandler](p)
	defer h.Close()
	if err := view7.call(slotViewPrintToPdf, uintptr(unsafe.Pointer(s)), uintptr(unsafe.Pointer(w.settings)), h.Ref()); err != nil {
		return err
	}
	return w.wait(p)
}

// platformRenderPDF renders htmlPath to pdfPath via WebView2. theme == "dark"
// keeps the report's dark print treatment.
func platformRenderPDF(htmlPath, pdfPath, theme string) error {
	done := make(chan error, 1)
	go func() {
		// Never unlocked: the thread, with its COM apartment, ends with the goroutine.
		runtime.LockOSThread()
		done <- renderOnThread(htmlPath, pdfPath, theme)
	}()
	if err := <-done; err != nil {
		return fmt.Errorf("render report PDF: %w", err)
	}
	return nil
}

// renderOnThread builds the hidden WebView2, prints and tears it down. The
// calling goroutine must be locked to its thread.
func renderOnThread(htmlPath, pdfPath, theme string) error {
	// S_FALSE only says COM was already initialised on this thread.
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(windows.S_FALSE)) {
		return fmt.Errorf("start COM: %w", err)
	}
	defer windows.CoUninitialize()

	class, err := windows.UTF16PtrFromString("STATIC")
	if err != nil {
		return err
	}
	hwndMessage := ^uintptr(2) // HWND_MESSAGE: never shown
	hwnd, _, werr := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		return fmt.Errorf("create print window: %w", werr)
	}
	defer func() { _, _, _ = procDestroyWindow.Call(hwnd) }()

	w := &webView{nav: &pending{}, deadline: time.Now().Add(pdfRenderTimeout)}

	// A data folder of its own: WebView2 refuses to share one with a view
	// opened with other options, such as the app window's.
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	envDone := &pending{}
	if err := webviewloader.CreateCoreWebView2EnvironmentWithOptions(envDone,
		webviewloader.WithUserDataFolder(filepath.Join(cache, "bounty-runner", "pdf-webview2"))); err != nil {
		return fmt.Errorf("start WebView2: %w", err)
	}
	if err := w.wait(envDone); err != nil {
		return fmt.Errorf("start WebView2: %w", err)
	}
	env := envDone.obj
	defer env.release()

	ctlDone := &pending{}
	ctlHandler := combridge.New[controllerHandler](ctlDone)
	defer ctlHandler.Close()
	if err := env.call(slotEnvCreateController, hwnd, ctlHandler.Ref()); err != nil {
		return fmt.Errorf("create WebView2: %w", err)
	}
	if err := w.wait(ctlDone); err != nil {
		return fmt.Errorf("create WebView2: %w", err)
	}
	ctl := ctlDone.obj
	defer ctl.release()
	defer func() { _ = ctl.call(slotControllerClose) }()

	if err := ctl.call(slotControllerWebView, uintptr(unsafe.Pointer(&w.view))); err != nil {
		return err
	}
	defer w.view.release()

	// The report is untrusted scan data: give it no channel back to the process
	// and no dialogs that would stall the render.
	var settings *comObject
	if err := w.view.call(slotViewGetSettings, uintptr(unsafe.Pointer(&settings))); err != nil {
		return err
	}
	defer settings.release()
	for _, slot := range []int{slotSetWebMessage, slotSetScriptDialogs, slotSetHostObjects} {
		if err := settings.call(slot, 0); err != nil {
			return err
		}
	}

	var env6 *comObject
	if err := env.call(slotQueryInterface, uintptr(unsafe.Pointer(&iidEnv6)), uintptr(unsafe.Pointer(&env6))); err != nil {
		return fmt.Errorf("the WebView2 runtime is too old to print: %w", err)
	}
	defer env6.release()
	if err := env6.call(slotEnvCreatePrintSet, uintptr(unsafe.Pointer(&w.settings))); err != nil {
		return err
	}
	defer w.settings.release()
	// Without backgrounds the dark theme prints light text on white.
	if err := w.settings.call(slotSetPrintBackgrounds, 1); err != nil {
		return err
	}

	navHandler := combridge.New[navigationHandler](w.nav)
	defer navHandler.Close()
	var token int64
	if err := w.view.call(slotViewAddNavCompleted, navHandler.Ref(), uintptr(unsafe.Pointer(&token))); err != nil {
		return err
	}

	return renderPage(w, htmlPath, pdfPath, theme)
}
