package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tzpythoncenter"
	"tzpythoncenter/internal/config"
	"tzpythoncenter/internal/httpapi"
	"tzpythoncenter/internal/service"
	"tzpythoncenter/internal/store"
)

func main() {
	var (
		dataDir     = flag.String("data-dir", "", "数据目录（默认 %LOCALAPPDATA%\\tzpythoncenter 或 ~/.cache/tzpythoncenter）")
		listen      = flag.String("listen", ":9000", "监听地址，如 :9000 或 0.0.0.0:9000")
		adminPass   = flag.String("admin-password", "", "首次启动时设置管理员 admin 的初始密码（不填则随机生成并打印）")
		resetAdmin  = flag.Bool("reset-admin", false, "重置管理员密码为随机密码并退出")
		showVersion = flag.Bool("version", false, "显示版本号并退出")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println(config.AppName, config.Version)
		return
	}

	dir := *dataDir
	if dir == "" {
		dir = config.DefaultDataDir()
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "数据目录无效:", err)
		os.Exit(1)
	}
	dir = absDir
	if err := os.MkdirAll(dir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "创建数据目录失败:", err)
		os.Exit(1)
	}
	_ = os.MkdirAll(filepath.Join(dir, "logs"), 0o755)

	logPath := filepath.Join(dir, "logs", "app.log")
	logFile, lerr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if lerr == nil {
		log.SetOutput(io.MultiWriter(os.Stdout, logFile))
		defer logFile.Close()
	} else {
		log.SetOutput(os.Stdout)
	}
	log.SetFlags(log.LstdFlags)
	log.Printf("========== %s v%s ==========", config.AppName, config.Version)

	db, err := store.Open(filepath.Join(dir, "center.db"))
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer db.Close()
	if err := store.Migrate(db, tzpythoncenter.MigrationsFS); err != nil {
		log.Fatalf("数据库迁移失败: %v", err)
	}

	svc := service.New(db, dir, config.Version, log.Printf)
	if *resetAdmin {
		pw, err := svc.ResetAdminPassword()
		if err != nil {
			log.Fatalf("重置管理员密码失败: %v", err)
		}
		_ = os.WriteFile(filepath.Join(dir, "initial_admin_password.txt"), []byte(pw+"\n"), 0o600)
		fmt.Printf("管理员账号: %s\n新密码: %s\n（已写入 %s）\n", service.DefaultAdminUser, pw, filepath.Join(dir, "initial_admin_password.txt"))
		return
	}

	created, pw, err := svc.EnsureInitialAdmin(*adminPass)
	if err != nil {
		log.Fatalf("初始化管理员失败: %v", err)
	}
	if created {
		_ = os.WriteFile(filepath.Join(dir, "initial_admin_password.txt"), []byte(pw+"\n"), 0o600)
		log.Printf("======================================================")
		log.Printf(" 已创建管理员账号: %s", service.DefaultAdminUser)
		log.Printf(" 初始密码: %s", pw)
		log.Printf(" （同时写入 %s，登录后请尽快修改）", filepath.Join(dir, "initial_admin_password.txt"))
		log.Printf("======================================================")
	}

	ln, err := net.Listen("tcp", *listen)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", *listen, err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	log.Printf("数据目录: %s", dir)
	log.Printf("监听地址: %s", ln.Addr().String())
	log.Printf("管理台: http://127.0.0.1:%d/", port)
	log.Printf("上报地址: POST http://<本机IP>:%d/api/report", port)
	tokens, _ := svc.ListTokens()
	if len(tokens) == 0 {
		log.Printf("提示：尚未创建上报令牌，请登录管理台在「上报令牌」页创建后填入教师机上报配置。")
	}

	srv := &http.Server{
		Handler:           httpapi.New(svc, config.AppName, tzpythoncenter.WebFS()).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP 服务退出: %v", err)
		}
	}()

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	<-sig
	log.Printf("正在关闭...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = srv.Shutdown(ctx)
	cancel()
}
