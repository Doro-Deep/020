// Package config 提供系统配置管理功能
package config

import (
	"os"
	"path/filepath"
	"time"

	"github.com/spf13/viper"
)

// Config 系统全局配置结构
type Config struct {
	// 服务器配置
	Server ServerConfig `mapstructure:"server"`

	// 存储配置
	Storage StorageConfig `mapstructure:"storage"`

	// 数据库配置
	Database DatabaseConfig `mapstructure:"database"`

	// 权限配置
	Auth AuthConfig `mapstructure:"auth"`

	// 生命周期管理配置
	Lifecycle LifecycleConfig `mapstructure:"lifecycle"`

	// 限速配置
	RateLimit RateLimitConfig `mapstructure:"rate_limit"`

	// 日志配置
	Log LogConfig `mapstructure:"log"`
}

// ServerConfig HTTP服务器配置
type ServerConfig struct {
	// 监听地址
	Host string `mapstructure:"host"`

	// 监听端口
	Port int `mapstructure:"port"`

	// 读写超时时间
	ReadTimeout  time.Duration `mapstructure:"read_timeout"`
	WriteTimeout time.Duration `mapstructure:"write_timeout"`

	// 最大请求体大小（字节）
	MaxBodySize int64 `mapstructure:"max_body_size"`
}

// StorageConfig 文件存储配置
type StorageConfig struct {
	// 基础存储目录
	BasePath string `mapstructure:"base_path"`

	// 分片存储目录
	ChunkPath string `mapstructure:"chunk_path"`

	// 文件存储目录
	FilePath string `mapstructure:"file_path"`

	// 临时文件目录
	TempPath string `mapstructure:"temp_path"`

	// 分片大小（字节），默认 5MB
	ChunkSize int64 `mapstructure:"chunk_size"`

	// 并发上传分片数量
	MaxConcurrentChunks int `mapstructure:"max_concurrent_chunks"`
}

// DatabaseConfig 数据库配置
type DatabaseConfig struct {
	// 数据库类型：sqlite, mysql, postgres
	Type string `mapstructure:"type"`

	// 连接字符串
	DSN string `mapstructure:"dsn"`

	// 连接池配置
	MaxOpenConns int `mapstructure:"max_open_conns"`
	MaxIdleConns int `mapstructure:"max_idle_conns"`
}

// AuthConfig 权限认证配置
type AuthConfig struct {
	// JWT密钥
	JWTSecret string `mapstructure:"jwt_secret"`

	// Token过期时间
	TokenExpire time.Duration `mapstructure:"token_expire"`

	// 管理员密码（默认）
	AdminPassword string `mapstructure:"admin_password"`
}

// LifecycleConfig 文件生命周期配置
type LifecycleConfig struct {
	// 是否启用过期清理
	EnableCleanup bool `mapstructure:"enable_cleanup"`

	// 清理任务执行时间（Cron表达式）
	CleanupCron string `mapstructure:"cleanup_cron"`

	// 临时文件过期时间（小时）
	TempFileExpire time.Duration `mapstructure:"temp_file_expire"`

	// 未完成上传的分片过期时间（小时）
	ChunkExpire time.Duration `mapstructure:"chunk_expire"`
}

// RateLimitConfig 限速配置
type RateLimitConfig struct {
	// 是否启用上传播限速
	EnableUploadLimit bool `mapstructure:"enable_upload_limit"`

	// 是否启用下载限速
	EnableDownloadLimit bool `mapstructure:"enable_download_limit"`

	// 上传速度限制（字节/秒），0 表示不限制
	UploadSpeedLimit int64 `mapstructure:"upload_speed_limit"`

	// 下载速度限制（字节/秒），0 表示不限制
	DownloadSpeedLimit int64 `mapstructure:"download_speed_limit"`

	// 突发流量限制（字节）
	BurstLimit int64 `mapstructure:"burst_limit"`
}

// LogConfig 日志配置
type LogConfig struct {
	// 日志级别：debug, info, warn, error
	Level string `mapstructure:"level"`

	// 日志格式：text, json
	Format string `mapstructure:"format"`

	// 日志输出路径，空表示标准输出
	Output string `mapstructure:"output"`
}

// 全局配置实例
var globalConfig *Config

// InitConfig 初始化配置
// 优先读取环境变量，然后读取配置文件
func InitConfig(configPath ...string) error {
	// 设置默认值
	setDefaults()

	// 读取配置文件
	if len(configPath) > 0 && configPath[0] != "" {
		viper.SetConfigFile(configPath[0])
	} else {
		// 查找配置文件
		viper.SetConfigName("config")
		viper.SetConfigType("yaml")
		viper.AddConfigPath(".")
		viper.AddConfigPath("./configs")
		viper.AddConfigPath("/etc/distributed-storage")
	}

	// 读取环境变量
	viper.AutomaticEnv()

	// 读取配置文件
	if err := viper.ReadInConfig(); err != nil {
		// 如果找不到配置文件，使用默认配置
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return err
		}
	}

	// 解析配置
	globalConfig = &Config{}
	if err := viper.Unmarshal(globalConfig); err != nil {
		return err
	}

	// 初始化存储目录
	if err := initStorageDirs(); err != nil {
		return err
	}

	return nil
}

// setDefaults 设置默认配置值
func setDefaults() {
	// 服务器默认配置
	viper.SetDefault("server.host", "0.0.0.0")
	viper.SetDefault("server.port", 8080)
	viper.SetDefault("server.read_timeout", 30*time.Second)
	viper.SetDefault("server.write_timeout", 30*time.Second)
	viper.SetDefault("server.max_body_size", 100*1024*1024) // 100MB

	// 存储默认配置
	viper.SetDefault("storage.base_path", "./data")
	viper.SetDefault("storage.chunk_path", "./data/chunks")
	viper.SetDefault("storage.file_path", "./data/files")
	viper.SetDefault("storage.temp_path", "./data/temp")
	viper.SetDefault("storage.chunk_size", 5*1024*1024) // 5MB
	viper.SetDefault("storage.max_concurrent_chunks", 5)

	// 数据库默认配置（SQLite）
	viper.SetDefault("database.type", "sqlite")
	viper.SetDefault("database.dsn", "./data/storage.db")
	viper.SetDefault("database.max_open_conns", 10)
	viper.SetDefault("database.max_idle_conns", 5)

	// 权限默认配置
	viper.SetDefault("auth.jwt_secret", "default-secret-key-change-in-production")
	viper.SetDefault("auth.token_expire", 24*time.Hour)
	viper.SetDefault("auth.admin_password", "admin123")

	// 生命周期默认配置
	viper.SetDefault("lifecycle.enable_cleanup", true)
	viper.SetDefault("lifecycle.cleanup_cron", "0 3 * * *") // 每天凌晨3点
	viper.SetDefault("lifecycle.temp_file_expire", 24*time.Hour)
	viper.SetDefault("lifecycle.chunk_expire", 7*24*time.Hour) // 7天

	// 限速默认配置（不限制）
	viper.SetDefault("rate_limit.enable_upload_limit", false)
	viper.SetDefault("rate_limit.enable_download_limit", false)
	viper.SetDefault("rate_limit.upload_speed_limit", 0) // 0 表示不限制
	viper.SetDefault("rate_limit.download_speed_limit", 0)
	viper.SetDefault("rate_limit.burst_limit", 10*1024*1024) // 10MB 突发

	// 日志默认配置
	viper.SetDefault("log.level", "info")
	viper.SetDefault("log.format", "text")
	viper.SetDefault("log.output", "")
}

// initStorageDirs 初始化存储目录
func initStorageDirs() error {
	dirs := []string{
		globalConfig.Storage.BasePath,
		globalConfig.Storage.ChunkPath,
		globalConfig.Storage.FilePath,
		globalConfig.Storage.TempPath,
	}

	for _, dir := range dirs {
		if err := os.MkdirAll(filepath.Clean(dir), 0755); err != nil {
			return err
		}
	}

	return nil
}

// GetConfig 获取全局配置
func GetConfig() *Config {
	return globalConfig
}

// GetStorageConfig 获取存储配置
func GetStorageConfig() *StorageConfig {
	return &globalConfig.Storage
}

// GetAuthConfig 获取权限配置
func GetAuthConfig() *AuthConfig {
	return &globalConfig.Auth
}

// GetLifecycleConfig 获取生命周期配置
func GetLifecycleConfig() *LifecycleConfig {
	return &globalConfig.Lifecycle
}

// GetRateLimitConfig 获取限速配置
func GetRateLimitConfig() *RateLimitConfig {
	return &globalConfig.RateLimit
}
