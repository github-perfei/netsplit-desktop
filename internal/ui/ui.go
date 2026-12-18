package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

//go:embed assets/*
var assetsFS embed.FS

var (
	dwmapi                           = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmSetWindowAttribute        = dwmapi.NewProc("DwmSetWindowAttribute")
	user32                           = windows.NewLazySystemDLL("user32.dll")
	procSetProcessDpiAwarenessCtx    = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForSystem              = user32.NewProc("GetDpiForSystem")
	procSystemParametersInfoW        = user32.NewProc("SystemParametersInfoW")
	shcore                           = windows.NewLazySystemDLL("shcore.dll")
	procSetProcessDpiAwareness       = shcore.NewProc("SetProcessDpiAwareness")
)

const (
	dwmwaUseImmersiveDarkMode      = 20
	dwmwaUseImmersiveDarkModeWin10 = 19
	spiGetWorkArea                 = 0x0030
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

// EnableHighDPI declares Per-Monitor V2 DPI awareness at runtime (complementing the embedded manifest)
// so Windows renders WebView2, titlebars, tray menus, and dialogs at native display resolution instead
// of bitmap-stretching a 96-DPI image.
func EnableHighDPI() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (DPI_AWARENESS_CONTEXT)-4
	const perMonitorV2 = ^uintptr(3)
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		if ret, _, _ := procSetProcessDpiAwarenessCtx.Call(perMonitorV2); ret != 0 {
			return
		}
	}
	// Fallback for older Windows 10/8.1: PROCESS_PER_MONITOR_DPI_AWARE = 2
	if procSetProcessDpiAwareness.Find() == nil {
		_, _, _ = procSetProcessDpiAwareness.Call(2)
	}
}

func systemDPI() int {
	if procGetDpiForSystem.Find() == nil {
		if dpi, _, _ := procGetDpiForSystem.Call(); dpi >= 96 && dpi <= 480 {
			return int(dpi)
		}
	}
	return 96
}

func scaledWindowSize(logicalW, logicalH int) (int, int) {
	dpi := systemDPI()
	physW := logicalW * dpi / 96
	physH := logicalH * dpi / 96

	var rc winRect
	if ret, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&rc)), 0); ret != 0 {
		workW := int(rc.Right - rc.Left)
		workH := int(rc.Bottom - rc.Top)
		maxW := workW * 92 / 100
		maxH := workH * 92 / 100
		if maxW > 0 && physW > maxW {
			physW = maxW
		}
		if maxH > 0 && physH > maxH {
			physH = maxH
		}
	}
	return physW, physH
}

func AssetsHandler() http.Handler {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.FileServer(http.FS(sub))
}

func isWindowsDarkMode() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return false
	}
	return val == 0
}

func applyTitlebarTheme(hwnd uintptr, dark bool) {
	if hwnd == 0 {
		return
	}
	var useDark uint32
	if dark {
		useDark = 1
	}
	for _, attr := range []uintptr{dwmwaUseImmersiveDarkMode, dwmwaUseImmersiveDarkModeWin10} {
		ret, _, _ := procDwmSetWindowAttribute.Call(
			hwnd,
			attr,
			uintptr(unsafe.Pointer(&useDark)),
			unsafe.Sizeof(useDark),
		)
		if ret == 0 {
			break
		}
	}
}

func RunWindow(url string) error {
	EnableHighDPI()

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "NetSplitWebView2")
	_ = os.MkdirAll(dataDir, 0o755)

	physW, physH := scaledWindowSize(1180, 780)
	minW, minH := scaledWindowSize(860, 560)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "NetSplit — 双网智能分流助手",
			Width:  uint(physW),
			Height: uint(physH),
			Center: true,
		},
	})
	if w == nil {
		return os.ErrInvalid
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	applyTitlebarTheme(hwnd, isWindowsDarkMode())
	_ = w.Bind("netsplitSetDarkTitlebar", func(dark bool) error {
		w.Dispatch(func() {
			applyTitlebarTheme(uintptr(w.Window()), dark)
		})
		return nil
	})

	w.SetSize(minW, minH, webview2.HintMin)
	w.Navigate(url)
	w.Run()
	return nil
}
