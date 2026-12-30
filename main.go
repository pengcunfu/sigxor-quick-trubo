package main

import (
	"embed"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"

	"SigxorVpn/internal/updater"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	// 自更新助手模式：以 --apply-update 启动的第二进程，不创建窗口，
	// 等待旧进程退出后完成 exe 备份、替换、重启与看门狗回滚。
	if updater.IsApplyHelper(os.Args[1:]) {
		os.Exit(updater.RunApplyHelper(os.Args[1:]))
	}

	app := NewApp()

	err := wails.Run(&options.App{
		Title:     "燧岚VPN",
		Width:     1100,
		Height:    700,
		MinWidth:  960,
		MinHeight: 600,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 244, G: 246, B: 248, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			Theme: windows.Light,
		},
	})
	if err != nil {
		println("Error:", err.Error())
	}
}
