package main

import (
	"context"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"snmpdesk/internal/desktopassets"
	"snmpdesk/internal/httpapi"
	"snmpdesk/internal/jobs"
	"snmpdesk/internal/snmp"
	"snmpdesk/internal/store"
)

func main() {
	configDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatalf("获取用户数据目录失败: %v", err)
	}
	assets, err := fs.Sub(desktopassets.FS(), "assets")
	if err != nil {
		log.Fatalf("加载桌面前端资源失败: %v", err)
	}
	databasePath := strings.TrimSpace(os.Getenv("SNMPTEST_DB_PATH"))
	if databasePath == "" {
		databasePath = filepath.Join(configDir, "SNMP Desk", "history.sqlite")
	}
	history, err := store.Open(databasePath)
	if err != nil {
		log.Fatalf("打开本地历史记录失败: %v", err)
	}
	defer history.Close()
	if err := history.MarkInterrupted(context.Background()); err != nil {
		log.Fatalf("恢复未完成任务状态失败: %v", err)
	}
	if err := history.PruneBefore(context.Background(), time.Now().UTC().Add(-30*24*time.Hour)); err != nil {
		log.Printf("清理过期历史失败: %v", err)
	}

	manager := jobs.NewManager(snmp.Client{})
	manager.SetHistory(history)
	manager.EnableSet(strings.EqualFold(os.Getenv("SNMPTEST_ALLOW_SET"), "true"))
	defer manager.Close()

	bridge := &DesktopBridge{}
	err = wails.Run(&options.App{
		Title:            "SNMP Desk",
		Width:            1440,
		Height:           960,
		MinWidth:         1000,
		MinHeight:        700,
		Frameless:        true,
		BackgroundColour: options.NewRGB(244, 246, 251),
		AssetServer:      &assetserver.Options{Handler: httpapi.NewHandler(manager, "", assets, history)},
		Bind:             []any{bridge},
		OnStartup:        func(ctx context.Context) { bridge.ctx = ctx },
		OnShutdown:       func(context.Context) { manager.Close() },
	})
	if err != nil {
		log.Fatal(err)
	}
}
