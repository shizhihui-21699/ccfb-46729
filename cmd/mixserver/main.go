// Command mixserver 启动混凝土配合比设计 HTTP 服务。
//
//	go run ./cmd/mixserver -addr :8080
//
// 接口：
//
//	POST /api/v1/design             配合比设计（核心）
//	POST /api/v1/convert-moisture   已知配合比 + 含水率 → 施工配合比
//	GET  /api/v1/tables              内置规程查表数据
//	GET  /healthz                    健康检查
//	GET  /                           技术员网页
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"concretemix/internal/api"
)

func main() {
	addr := flag.String("addr", envOr("MIX_ADDR", ":8080"), "监听地址，如 :8080 或 127.0.0.1:9000")
	readTimeout := flag.Duration("read-timeout", 15*time.Second, "HTTP 读超时")
	writeTimeout := flag.Duration("write-timeout", 30*time.Second, "HTTP 写超时")
	flag.Parse()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.NewRouter(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       *readTimeout,
		WriteTimeout:      *writeTimeout,
		IdleTimeout:       60 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	go func() {
		log.Printf("混凝土配合比设计服务启动: http://localhost%s （网页 /，接口 /api/v1/design）", *addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("服务启动失败: %v", err)
		}
	}()

	<-stop
	log.Println("收到退出信号，正在关闭服务…")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("优雅关闭失败: %v", err)
	}
	log.Println("服务已停止")
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
