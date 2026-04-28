// Package main 程序入口
package main

import (
	"distributed-file-storage/internal/api"
	"distributed-file-storage/internal/config"
	"distributed-file-storage/internal/model"
	"distributed-file-storage/internal/service"
	"flag"
	"log"
	"os"
	"os/signal"
	"syscall"
)

var (
	configPath string
)

func init() {
	flag.StringVar(&configPath, "config", "", "配置文件路径")
	flag.Parse()
}

func main() {
	log.Println("Starting Distributed File Storage System...")

	// 1. 初始化配置
	if err := config.InitConfig(configPath); err != nil {
		log.Fatalf("Failed to initialize config: %v", err)
	}
	log.Println("Config initialized successfully")

	// 2. 初始化数据库
	cfg := config.GetConfig()
	if err := model.InitDB(&cfg.Database); err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	log.Println("Database initialized successfully")

	// 3. 初始化服务
	db := model.GetDB()

	// 认证服务
	authService := service.NewAuthService(db, config.GetAuthConfig())

	// 存储服务
	storageService := service.NewStorageService(db, config.GetStorageConfig())

	// 上传服务
	uploadService := service.NewUploadService(db, config.GetStorageConfig())

	// 设置服务引用
	storageService.SetUploadService(uploadService)
	uploadService.SetStorageService(storageService)

	// 生命周期服务
	lifecycleService := service.NewLifecycleService(
		config.GetLifecycleConfig(),
		config.GetStorageConfig(),
	)
	lifecycleService.SetStorageService(storageService)

	// 限速服务
	rateLimitService := service.NewRateLimitService(config.GetRateLimitConfig())

	// 4. 启动生命周期管理
	if err := lifecycleService.Start(); err != nil {
		log.Fatalf("Failed to start lifecycle service: %v", err)
	}
	defer lifecycleService.Stop()

	// 5. 初始化处理器和中间件
	authHandler := api.NewAuthHandler(authService)
	fileHandler := api.NewFileHandler(storageService, uploadService, rateLimitService)
	adminHandler := api.NewAdminHandler(authService, storageService, lifecycleService)
	middleware := api.NewMiddleware(authService)

	// 6. 设置路由
	router := api.SetupRouter(authHandler, fileHandler, adminHandler, middleware)

	// 7. 启动服务器（非阻塞）
	go func() {
		if err := api.StartServer(router, &cfg.Server); err != nil {
			log.Fatalf("Failed to start server: %v", err)
		}
	}()

	log.Printf("Server is running on http://%s:%d", cfg.Server.Host, cfg.Server.Port)
	log.Println("Distributed File Storage System started successfully!")
	log.Println("Default admin user: admin / admin123")

	// 8. 等待关闭信号
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down...")
	log.Println("Distributed File Storage System stopped")
}
