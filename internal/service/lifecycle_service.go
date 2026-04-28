package service

import (
	"distributed-file-storage/internal/config"
	"distributed-file-storage/internal/model"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/robfig/cron/v3"
	"gorm.io/gorm"
)

// LifecycleService 文件生命周期管理服务
// 负责文件过期管理、自动清理、临时文件清理
type LifecycleService struct {
	db          *gorm.DB
	config      *config.LifecycleConfig
	storageCfg  *config.StorageConfig
	cron        *cron.Cron
	storageSvc  *StorageService
}

// NewLifecycleService 创建生命周期管理服务实例
func NewLifecycleService(db *gorm.DB, cfg *config.LifecycleConfig, storageCfg *config.StorageConfig) *LifecycleService {
	return &LifecycleService{
		db:         db,
		config:     cfg,
		storageCfg: storageCfg,
	}
}

// SetStorageService 设置存储服务引用
func (s *LifecycleService) SetStorageService(storageSvc *StorageService) {
	s.storageSvc = storageSvc
}

// Start 启动定时清理任务
func (s *LifecycleService) Start() error {
	if !s.config.EnableCleanup {
		log.Println("Lifecycle cleanup is disabled")
		return nil
	}

	s.cron = cron.New()

	// 添加定时清理任务
	_, err := s.cron.AddFunc(s.config.CleanupCron, func() {
		log.Println("Starting scheduled cleanup task...")
		s.Cleanup()
		log.Println("Scheduled cleanup task completed")
	})

	if err != nil {
		return err
	}

	s.cron.Start()
	log.Printf("Lifecycle service started with cron: %s", s.config.CleanupCron)
	return nil
}

// Stop 停止定时清理任务
func (s *LifecycleService) Stop() {
	if s.cron != nil {
		s.cron.Stop()
		log.Println("Lifecycle service stopped")
	}
}

// Cleanup 执行清理任务
func (s *LifecycleService) Cleanup() {
	// 1. 清理过期文件
	s.cleanupExpiredFiles()

	// 2. 清理临时文件
	s.cleanupTempFiles()

	// 3. 清理过期上传会话
	s.cleanupExpiredUploadSessions()

	// 4. 清理孤立的分片文件
	s.cleanupOrphanedChunks()
}

// cleanupExpiredFiles 清理过期文件
func (s *LifecycleService) cleanupExpiredFiles() {
	now := time.Now()

	// 查找过期的文件
	var expiredFiles []model.File
	if err := s.db.Where("expire_at IS NOT NULL AND expire_at < ? AND status = ?",
		now, model.StatusCompleted).Find(&expiredFiles).Error; err != nil {
		log.Printf("Failed to find expired files: %v", err)
		return
	}

	if len(expiredFiles) == 0 {
		return
	}

	cleanedCount := 0
	for _, file := range expiredFiles {
		// 减少引用计数
		var newRefCount int
		if err := s.db.Model(&file).Update("reference_count", gorm.Expr("reference_count - 1")).Error; err != nil {
			log.Printf("Failed to update reference count for file %s: %v", file.FileUUID, err)
			continue
		}

		s.db.Model(&file).Select("reference_count").Scan(&newRefCount)

		if newRefCount <= 0 {
			// 删除文件记录
			if err := s.db.Delete(&file).Error; err != nil {
				log.Printf("Failed to delete file record %s: %v", file.FileUUID, err)
				continue
			}

			// 删除物理文件
			if _, err := os.Stat(file.StoragePath); err == nil {
				if err := os.Remove(file.StoragePath); err != nil {
					log.Printf("Failed to delete physical file %s: %v", file.StoragePath, err)
				}
			}

			// 更新状态为已过期
			s.db.Model(&model.File{}).Where("id = ?", file.ID).Update("status", model.StatusExpired)

			cleanedCount++
			log.Printf("Expired file cleaned: fileUUID=%s, originalName=%s", file.FileUUID, file.OriginalName)
		}
	}

	log.Printf("Expired files cleanup completed: %d files cleaned", cleanedCount)
}

// cleanupTempFiles 清理临时文件
func (s *LifecycleService) cleanupTempFiles() {
	tempPath := s.storageCfg.TempPath
	if tempPath == "" {
		return
	}

	// 检查临时目录是否存在
	if _, err := os.Stat(tempPath); os.IsNotExist(err) {
		return
	}

	// 计算过期时间
	cutoffTime := time.Now().Add(-s.config.TempFileExpire)

	cleanedCount := 0
	err := filepath.Walk(tempPath, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// 跳过目录
		if info.IsDir() {
			return nil
		}

		// 检查文件修改时间
		if info.ModTime().Before(cutoffTime) {
			if err := os.Remove(path); err != nil {
				log.Printf("Failed to remove temp file %s: %v", path, err)
			} else {
				cleanedCount++
				log.Printf("Temp file cleaned: %s", path)
			}
		}

		return nil
	})

	if err != nil {
		log.Printf("Failed to walk temp directory: %v", err)
	}

	log.Printf("Temp files cleanup completed: %d files cleaned", cleanedCount)
}

// cleanupExpiredUploadSessions 清理过期的上传会话
func (s *LifecycleService) cleanupExpiredUploadSessions() {
	now := time.Now()

	// 查找过期的会话
	var expiredSessions []model.UploadSession
	if err := s.db.Where("expire_at < ?", now).Find(&expiredSessions).Error; err != nil {
		log.Printf("Failed to find expired sessions: %v", err)
		return
	}

	if len(expiredSessions) == 0 {
		return
	}

	cleanedCount := 0
	for _, session := range expiredSessions {
		// 检查相关文件
		var file model.File
		if err := s.db.First(&file, session.FileID).Error; err != nil {
			// 文件不存在，直接删除会话
			s.db.Delete(&session)
			cleanedCount++
			continue
		}

		// 如果文件还在上传中，检查是否有其他活跃会话
		if file.Status == model.StatusUploading {
			var activeSessions int64
			s.db.Model(&model.UploadSession{}).
				Where("file_id = ? AND id != ? AND expire_at > ?", file.ID, session.ID, now).
				Count(&activeSessions)

			if activeSessions == 0 {
				// 没有其他活跃会话，删除文件
				s.storageSvc.DeleteFile(file.FileUUID, file.OwnerID, true)
				log.Printf("Incomplete upload cleaned: fileUUID=%s", file.FileUUID)
			}
		}

		// 删除会话
		s.db.Delete(&session)
		cleanedCount++
	}

	log.Printf("Expired sessions cleanup completed: %d sessions cleaned", cleanedCount)
}

// cleanupOrphanedChunks 清理孤立的分片文件
func (s *LifecycleService) cleanupOrphanedChunks() {
	chunkPath := s.storageCfg.ChunkPath
	if chunkPath == "" {
		return
	}

	// 检查分片目录是否存在
	if _, err := os.Stat(chunkPath); os.IsNotExist(err) {
		return
	}

	// 计算过期时间（分片过期时间）
	cutoffTime := time.Now().Add(-s.config.ChunkExpire)

	cleanedCount := 0
	// 遍历分片目录下的子目录（每个文件的分片目录）
	entries, err := os.ReadDir(chunkPath)
	if err != nil {
		log.Printf("Failed to read chunk directory: %v", err)
		return
	}

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		fileUUID := entry.Name()
		dirPath := filepath.Join(chunkPath, fileUUID)

		// 检查目录修改时间
		info, err := entry.Info()
		if err != nil {
			continue
		}

		// 检查数据库中是否存在这个文件的上传记录
		var file model.File
		err = s.db.Where("file_uuid = ? AND status = ?", fileUUID, model.StatusUploading).First(&file).Error

		// 如果文件不存在或已完成上传，且目录已过期，则清理
		if err == gorm.ErrRecordNotFound || file.Status != model.StatusUploading {
			if info.ModTime().Before(cutoffTime) {
				if err := os.RemoveAll(dirPath); err != nil {
					log.Printf("Failed to remove orphaned chunk directory %s: %v", dirPath, err)
				} else {
					cleanedCount++
					log.Printf("Orphaned chunk directory cleaned: %s", dirPath)
				}
			}
		}
	}

	log.Printf("Orphaned chunks cleanup completed: %d directories cleaned", cleanedCount)
}

// SetFileExpiration 设置文件过期时间
func (s *LifecycleService) SetFileExpiration(fileUUID string, expireHours int) error {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil // 文件不存在
		}
		return err
	}

	if expireHours <= 0 {
		// 清除过期时间
		return s.db.Model(&file).Update("expire_at", nil).Error
	}

	// 设置过期时间
	expireAt := time.Now().Add(time.Duration(expireHours) * time.Hour)
	return s.db.Model(&file).Update("expire_at", &expireAt).Error
}

// GetExpiringFiles 获取即将过期的文件
func (s *LifecycleService) GetExpiringFiles(hours int) ([]model.File, error) {
	now := time.Now()
	cutoff := now.Add(time.Duration(hours) * time.Hour)

	var files []model.File
	err := s.db.Where("expire_at IS NOT NULL AND expire_at > ? AND expire_at <= ?", now, cutoff).
		Order("expire_at ASC").
		Find(&files).Error

	return files, err
}
