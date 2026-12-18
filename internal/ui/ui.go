package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"

	webview2 "github.com/jchv/go-webview2"
)

//go:embed assets/*
var assetsFS embed.FS

func AssetsHandler() http.Handler {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.FileServer(http.FS(sub))
}

func RunWindow(url string) error {
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "NetSplitWebView2")
	_ = os.MkdirAll(dataDir, 0o755)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "NetSplit — 双网智能分流助手",
			Width:  1120,
			Height: 740,
			Center: true,
		},
	})
	if w == nil {
		return os.ErrInvalid
	}
	defer w.Destroy()
	w.SetSize(1120, 740, webview2.HintNone)
	w.Navigate(url)
	w.Run()
	return nil
}
