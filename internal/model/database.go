// Package model 数据库连接和初始化
package model

import (
	"crypto/sha256"
	"distributed-file-storage/internal/config"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 全局数据库实例
var db *gorm.DB

// InitDB 初始化数据库连接
func InitDB(cfg *config.DatabaseConfig) error {
	var err error

	switch cfg.Type {
	case "sqlite":
		db, err = gorm.Open(sqlite.Open(cfg.DSN), &gorm.Config{
			Logger: logger.Default.LogMode(logger.Info),
		})
	default:
		return errors.New("unsupported database type: " + cfg.Type)
	}

	if err != nil {
		return fmt.Errorf("failed to connect database: %w", err)
	}

	// 配置连接池
	sqlDB, err := db.DB()
	if err != nil {
		return fmt.Errorf("failed to get database instance: %w", err)
	}

	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// 自动迁移表结构
	if err := autoMigrate(); err != nil {
		return fmt.Errorf("failed to migrate database: %w", err)
	}

	// 初始化默认数据
	if err := initDefaultData(); err != nil {
		return fmt.Errorf("failed to init default data: %w", err)
	}

	log.Println("Database initialized successfully")
	return nil
}

// GetDB 获取数据库实例
func GetDB() *gorm.DB {
	return db
}

// autoMigrate 自动迁移数据库表
func autoMigrate() error {
	return db.AutoMigrate(
		&User{},
		&File{},
		&Chunk{},
		&UploadSession{},
		&FileAccessLog{},
		&Permission{},
		&UserPermission{},
	)
}

// initDefaultData 初始化默认数据
func initDefaultData() error {
	// 检查管理员用户是否存在
	var adminCount int64
	db.Model(&User{}).Where("role = ?", RoleAdmin).Count(&adminCount)

	if adminCount == 0 {
		// 创建默认管理员用户
		admin := &User{
			Username: "admin",
			Role:     RoleAdmin,
			IsActive: true,
		}

		// 使用默认密码
		password := config.GetAuthConfig().AdminPassword
		if password == "" {
			password = "admin123"
		}

		// 加密密码
		hashedPassword, err := hashPassword(password)
		if err != nil {
			return err
		}
		admin.PasswordHash = hashedPassword

		if err := db.Create(admin).Error; err != nil {
			return fmt.Errorf("failed to create admin user: %w", err)
		}

		log.Println("Default admin user created (username: admin, password: admin123)")
	}

	// 初始化权限模板
	initPermissions()

	return nil
}

// initPermissions 初始化权限模板
func initPermissions() {
	permissions := []Permission{
		{
			Name:        "admin",
			Description: "管理员权限",
			CanUpload:   true,
			CanDownload: true,
			CanDelete:   true,
			CanShare:    true,
			CanManage:   true,
		},
		{
			Name:        "user",
			Description: "普通用户权限",
			CanUpload:   true,
			CanDownload: true,
			CanDelete:   true,
			CanShare:    true,
			CanManage:   false,
		},
		{
			Name:        "guest",
			Description: "访客权限",
			CanUpload:   false,
			CanDownload: true,
			CanDelete:   false,
			CanShare:    false,
			CanManage:   false,
		},
	}

	for _, perm := range permissions {
		var existing Permission
		if err := db.Where("name = ?", perm.Name).First(&existing).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				db.Create(&perm)
			}
		}
	}
}

// HashPassword 密码哈希（简化版，实际项目建议使用 bcrypt）
func HashPassword(password string) (string, error) {
	h := sha256.New()
	h.Write([]byte(password))
	return hex.EncodeToString(h.Sum(nil)), nil
}

// VerifyPassword 验证密码
func VerifyPassword(hashedPassword, password string) bool {
	inputHash, _ := HashPassword(password)
	return inputHash == hashedPassword
}
