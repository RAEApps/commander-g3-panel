package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

const appTitle = "Commander G3 Panel" // the window's, by which Attention finds it

func main() {
	// Let alerts sound before the user has clicked anything.
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--autoplay-policy=no-user-gesture-required")
	app := newApp()
	err := wails.Run(&options.App{
		Title:            appTitle,
		Width:            900, // the page sets the height to fit the codecs
		Height:           600,
		MinWidth:         900,
		MinHeight:        320,
		AssetServer:      &assetserver.Options{Assets: assets},
		BackgroundColour: options.NewRGB(212, 214, 216),
		OnStartup:        app.startup,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.shutdown,
		Bind:             []any{app},
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "RAEApps.CommanderG3Panel",
			OnSecondInstanceLaunch: app.secondCopy,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
