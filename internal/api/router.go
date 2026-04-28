package api

import (
	"distributed-file-storage/internal/config"
	"fmt"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

// SetupRouter 设置路由
func SetupRouter(
	authHandler *AuthHandler,
	fileHandler *FileHandler,
	adminHandler *AdminHandler,
	middleware *Middleware,
) *gin.Engine {
	router := gin.Default()

	// 健康检查
	router.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"code":    200,
			"status":  "ok",
			"version": "1.0.0",
		})
	})

	// API 路由组
	api := router.Group("/api")
	{
		// 认证路由（无需认证）
		auth := api.Group("/auth")
		{
			auth.POST("/login", authHandler.Login)
			auth.POST("/register", authHandler.Register)
		}

		// 需要认证的路由
		authRequired := api.Group("")
		authRequired.Use(middleware.JWTAuth())
		{
			// 用户信息
			authRequired.GET("/user/me", authHandler.GetCurrentUserInfo)

			// 文件相关路由
			files := authRequired.Group("/files")
			{
				// 初始化上传
				files.POST("/upload/init", fileHandler.InitUpload)
				// 上传分片
				files.POST("/upload/chunk", fileHandler.UploadChunk)
				// 获取上传进度
				files.GET("/upload/progress", fileHandler.GetUploadProgress)
				// 恢复上传（断点续传）
				files.GET("/upload/resume", fileHandler.ResumeUpload)
				// 完成上传
				files.POST("/upload/complete", fileHandler.CompleteUpload)

				// 文件列表
				files.GET("", fileHandler.ListFiles)
				// 删除文件
				files.DELETE("/:file_uuid", fileHandler.DeleteFile)
				// 设置文件公开/私有
				files.PUT("/:file_uuid/public", fileHandler.SetFilePublic)
			}

			// 下载文件（也支持匿名访问公开文件）
			// 放在外面使用可选认证
		}

		// 下载文件（支持可选认证，公开文件无需登录）
		api.GET("/files/download/:file_uuid", middleware.OptionalAuth(), fileHandler.DownloadFile)

		// 管理员路由
		admin := authRequired.Group("/admin")
		admin.Use(middleware.RequireAdmin())
		{
			// 用户管理
			admin.GET("/users", adminHandler.ListUsers)
			admin.PUT("/users/:user_id/status", adminHandler.UpdateUserStatus)
			admin.PUT("/users/:user_id/role", adminHandler.UpdateUserRole)

			// 系统管理
			admin.POST("/cleanup", adminHandler.TriggerCleanup)
			admin.GET("/stats", adminHandler.GetSystemStats)
		}
	}

	return router
}

// StartServer 启动HTTP服务器
func StartServer(router *gin.Engine, cfg *config.ServerConfig) error {
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)

	log.Printf("Starting server on %s", addr)
	log.Printf("Server read timeout: %v", cfg.ReadTimeout)
	log.Printf("Server write timeout: %v", cfg.WriteTimeout)

	server := &http.Server{
		Addr:         addr,
		Handler:      router,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		MaxHeaderBytes: 1 << 20, // 1MB
	}

	// 配置最大请求体大小
	router.MaxMultipartMemory = cfg.MaxBodySize

	return server.ListenAndServe()
}
