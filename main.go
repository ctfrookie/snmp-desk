package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"snmpdesk/internal/httpapi"
	"snmpdesk/internal/jobs"
	"snmpdesk/internal/snmp"
	"snmpdesk/internal/store"
)

//go:embed all:frontend/dist
var frontend embed.FS

func main() {
	address := envOr("SNMPTEST_ADDR", "127.0.0.1:8080")
	token := os.Getenv("SNMPTEST_TOKEN")
	if !isLoopbackAddress(address) && len(token) < 24 {
		log.Fatal("非本机监听必须设置至少 24 个字符的 SNMPTEST_TOKEN；Web 部署还应使用 HTTPS 反向代理")
	}

	assets, err := fs.Sub(frontend, "frontend/dist")
	if err != nil {
		log.Fatalf("加载前端资源失败: %v", err)
	}
	manager := jobs.NewManager(snmp.Client{})
	manager.EnableSet(strings.EqualFold(os.Getenv("SNMPTEST_ALLOW_SET"), "true"))
	configDir, err := os.UserConfigDir()
	if err != nil {
		configDir = "."
	}
	databasePath := envOr("SNMPTEST_DB_PATH", filepath.Join(configDir, "SNMP Desk", "history.sqlite"))
	history, err := store.Open(databasePath)
	if err != nil {
		log.Fatalf("打开本地历史记录失败: %v", err)
	}
	defer history.Close()
	defer manager.Close()
	if err := history.MarkInterrupted(context.Background()); err != nil {
		log.Fatalf("恢复未完成任务状态失败: %v", err)
	}
	if err := history.PruneBefore(context.Background(), time.Now().UTC().Add(-30*24*time.Hour)); err != nil {
		log.Printf("清理过期历史失败: %v", err)
	}
	manager.SetHistory(history)

	server := &http.Server{
		Addr:              address,
		Handler:           httpapi.NewHandler(manager, token, assets, history),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
		manager.Close()
	}()

	log.Printf("SNMP Desk listening on %s", address)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("HTTP 服务启动失败: %v", err)
	}
}

func isLoopbackAddress(address string) bool {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
