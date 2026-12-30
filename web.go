package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"skate/internal/app"
	"skate/internal/webui"
)

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func isLoopbackListen(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	return h == "127.0.0.1" || h == "localhost" || h == "::1" || h == "[::1]"
}

// runServer runs the headless web host: the same Go services and frontend as
// the desktop app, served over HTTP instead of a mygo window.
func runServer(args []string) {
	fl := flag.NewFlagSet("skate serve", flag.ExitOnError)
	listen := fl.String("listen", envOr("SKATE_WEB_LISTEN", "127.0.0.1:8080"), "HTTP 监听地址，例如 127.0.0.1:8080 或 0.0.0.0:8080")
	dataDir := fl.String("data-dir", envOr("SKATE_DATA_DIR", ""), "数据目录（默认与桌面端相同：~/.skate）")
	password := fl.String("password", envOr("SKATE_WEB_PASSWORD", ""), "已废弃：请改为首次访问 Web 控制台时设置管理密码（保留参数以兼容旧启动脚本）")
	insecure := fl.Bool("insecure", false, "已废弃：保留参数以兼容旧启动脚本")
	resetPassword := fl.Bool("reset-password", false, "清除已保存的 Web 管理密码（忘记密码时使用），退出后重新打开控制台即可重新设置")
	_ = password
	_ = insecure
	assetsDir := fl.String("assets-dir", "", "从指定目录提供前端资源（默认使用内嵌资源）")
	_ = fl.Parse(args)

	dir := strings.TrimSpace(*dataDir)
	if dir == "" {
		var err error
		dir, err = skateDataDir()
		if err != nil {
			log.Fatalf("resolve data dir: %v", err)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Fatalf("create data dir: %v", err)
	}
	if *resetPassword {
		if err := webui.ResetPassword(dir); err != nil {
			log.Fatalf("重置管理密码失败：%v", err)
		}
		log.Printf("已清除 Web 管理密码（数据目录 %s）。重启服务并重新打开 Web 控制台即可设置新的管理密码。", dir)
		return
	}

	host, _, err := net.SplitHostPort(*listen)
	if err != nil {
		log.Fatalf("无效的监听地址 %q：%v", *listen, err)
	}
	if !isLoopbackListen(host) {
		log.Printf("正在监听非本机地址 %s：Web 控制台已启用管理密码鉴权，请使用强密码", *listen)
	}

	core := app.NewCore("")
	core.SetMode("server")
	core.SetDataDir(dir)
	if err := core.Open(); err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer core.Close()

	cfg := webui.Config{DataDir: dir}
	if *assetsDir != "" {
		cfg.Assets = os.DirFS(*assetsDir)
	}
	handler, err := webui.New(core, cfg)
	if err != nil {
		log.Fatalf("初始化 Web 服务失败：%v", err)
	}

	if err := app.NewRuntimeService(core).AutoStart(); err != nil {
		log.Printf("auto-start proxy: %v", err)
	}

	srv := &http.Server{
		Addr:              *listen,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sig
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	schemeHost := *listen
	if strings.HasPrefix(schemeHost, ":") {
		schemeHost = "127.0.0.1" + schemeHost
	}
	log.Printf("skate web 已启动：http://%s（数据目录 %s）", schemeHost, dir)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Printf("Web 服务异常退出：%v", err)
		core.Close()
		os.Exit(1)
	}
}

// skateDataDir returns the directory holding all skate data. Development and
// installed builds share it, so settings and data carry across either.
func skateDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".skate"), nil
}
