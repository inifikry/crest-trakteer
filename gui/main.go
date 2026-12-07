package main

import (
	"embed"
	"path/filepath"

	"github.com/inifikry/crest-trakteer/internal/core"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// Create an instance of the app structure
	app := NewApp()

	// Data WebView2 (profil/cache Chromium) disimpan di satu folder
	// tetap di bawah folder config yang sama dengan CLI
	// (%APPDATA%\crest-trakteer\webview2). Tanpa ini, Wails membuat
	// satu folder per nama exe di %APPDATA%, jadi tiap rc menumpuk
	// folder baru (crest-trakteer-gui-v0.2.0-rc.N.exe).
	webviewDataPath := ""
	if p, err := core.DefaultConfigPath(); err == nil {
		webviewDataPath = filepath.Join(filepath.Dir(p), "webview2")
	}

	// Create application with options
	err := wails.Run(&options.App{
		Title:  "Crest-Trakteer",
		Width:  520,
		Height: 780,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 24, G: 24, B: 26, A: 1},
		Windows: &windows.Options{
			WebviewUserDataPath: webviewDataPath,
		},
		OnStartup: app.startup,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		println("Error:", err.Error())
	}
}
