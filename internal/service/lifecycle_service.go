package service

import (
	"distributed-file-storage/internal/config"
	"distributed-file-storage/internal/model"
	"log"
	"os"
	"path/filepath"
	"sync"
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

	// 清理任务锁，防止并发执行
	cleanupLock sync.Mutex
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
// 使用互斥锁防止并发执行
func (s *LifecycleService) Cleanup() {
	// 尝试获取锁，如果获取失败说明另一个清理任务正在执行
	if !s.cleanupLock.TryLock() {
		log.Println("Cleanup task is already running, skipping this execution")
		return
	}
	defer s.cleanupLock.Unlock()

	log.Println("Starting cleanup process...")

	// 1. 清理过期文件
	s.cleanupExpiredFiles()

	// 2. 清理临时文件
	s.cleanupTempFiles()

	// 3. 清理过期上传会话
	s.cleanupExpiredUploadSessions()

	// 4. 清理孤立的分片文件
	s.cleanupOrphanedChunks()

	log.Println("Cleanup process completed")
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
		log.Println("No expired files to clean")
		return
	}

	cleanedCount := 0
	for _, file := range expiredFiles {
		// 使用事务确保操作原子性
		err := s.db.Transaction(func(tx *gorm.DB) error {
			// 1. 先减少引用计数并获取最新值
			result := tx.Model(&file).Update("reference_count", gorm.Expr("reference_count - 1"))
			if result.Error != nil {
				return result.Error
			}

			// 2. 重新查询获取更新后的引用计数
			var updatedFile model.File
			if err := tx.Select("reference_count", "status").First(&updatedFile, file.ID).Error; err != nil {
				return err
			}

			// 3. 如果引用计数 <= 0，执行删除操作
			if updatedFile.ReferenceCount <= 0 {
				// 先更新状态为已过期（标记删除）
				if err := tx.Model(&updatedFile).Update("status", model.StatusExpired).Error; err != nil {
					log.Printf("Warning: failed to update file status: %v", err)
				}

				// 删除文件记录（软删除，因为有DeletedAt字段）
				if err := tx.Delete(&file).Error; err != nil {
					return err
				}

				// 删除物理文件
				if _, err := os.Stat(file.StoragePath); err == nil {
					if err := os.Remove(file.StoragePath); err != nil {
						log.Printf("Warning: failed to delete physical file %s: %v", file.StoragePath, err)
					}
				}

				// 清理分片目录（如果存在）
				chunkDir := filepath.Join(s.storageCfg.ChunkPath, file.FileUUID)
				if _, err := os.Stat(chunkDir); err == nil {
					os.RemoveAll(chunkDir)
				}

				cleanedCount++
				log.Printf("Expired file cleaned: fileUUID=%s, originalName=%s", file.FileUUID, file.OriginalName)
			} else {
				log.Printf("File reference decreased: fileUUID=%s, remaining references=%d", file.FileUUID, updatedFile.ReferenceCount)
			}

			return nil
		})

		if err != nil {
			log.Printf("Failed to clean file %s: %v", file.FileUUID, err)
			continue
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
		log.Println("No expired sessions to clean")
		return
	}

	cleanedCount := 0
	for _, session := range expiredSessions {
		// 使用事务
		err := s.db.Transaction(func(tx *gorm.DB) error {
			// 检查相关文件
			var file model.File
			if err := tx.First(&file, session.FileID).Error; err != nil {
				// 文件不存在，直接删除会话
				if err := tx.Delete(&session).Error; err != nil {
					return err
				}
				cleanedCount++
				return nil
			}

			// 如果文件还在上传中，检查是否有其他活跃会话
			if file.Status == model.StatusUploading {
				var activeSessions int64
				if err := tx.Model(&model.UploadSession{}).
					Where("file_id = ? AND id != ? AND expire_at > ?", file.ID, session.ID, now).
					Count(&activeSessions).Error; err != nil {
					log.Printf("Warning: failed to count active sessions: %v", err)
				}

				if activeSessions == 0 {
					// 没有其他活跃会话，删除文件
					// 先检查 storageSvc 是否可用
					if s.storageSvc != nil {
						if err := s.storageSvc.DeleteFile(file.FileUUID, file.OwnerID, true); err != nil {
							log.Printf("Warning: failed to delete incomplete file %s: %v", file.FileUUID, err)
						} else {
							log.Printf("Incomplete upload cleaned: fileUUID=%s", file.FileUUID)
						}
					} else {
						// storageSvc 不可用，手动清理
						log.Printf("Warning: storageSvc is nil, performing manual cleanup for file %s", file.FileUUID)

						// 删除分片目录
						chunkDir := filepath.Join(s.storageCfg.ChunkPath, file.FileUUID)
						if _, err := os.Stat(chunkDir); err == nil {
							os.RemoveAll(chunkDir)
						}

						// 更新文件状态为失败
						tx.Model(&file).Update("status", model.StatusFailed)
					}
				}
			}

			// 删除会话
			if err := tx.Delete(&session).Error; err != nil {
				return err
			}

			cleanedCount++
			return nil
		})

		if err != nil {
			log.Printf("Failed to clean session %s: %v", session.SessionID, err)
			continue
		}
	}

	log.Printf("Expired sessions cleanup completed: %d sessions cleaned", cleanedCount)
}

// cleanupOrphanedChunks 清理孤立的分片文件
// 孤立分片定义：
// 1. 文件已不存在于数据库
// 2. 文件存在但状态不是 uploading（已完成或已失败）
// 3. 文件状态是 uploading 但没有活跃的上传会话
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
	now := time.Now()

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

		// 检查是否应该清理
		shouldClean := false

		// 1. 检查数据库中是否存在这个文件的记录
		var file model.File
		err = s.db.Where("file_uuid = ?", fileUUID).First(&file).Error

		if err == gorm.ErrRecordNotFound {
			// 文件不存在于数据库，检查目录是否过期
			if info.ModTime().Before(cutoffTime) {
				shouldClean = true
				log.Printf("Orphaned chunk dir found (file not in DB): fileUUID=%s", fileUUID)
			}
		} else if err == nil {
			// 文件存在，检查状态
			if file.Status != model.StatusUploading {
				// 文件状态不是 uploading（已完成或已失败），可以清理
				if info.ModTime().Before(cutoffTime) {
					shouldClean = true
					log.Printf("Orphaned chunk dir found (file not uploading): fileUUID=%s, status=%s", fileUUID, file.Status)
				}
			} else {
				// 文件状态是 uploading，需要检查是否有活跃的上传会话
				var activeSessions int64
				if err := s.db.Model(&model.UploadSession{}).
					Where("file_id = ? AND expire_at > ?", file.ID, now).
					Count(&activeSessions).Error; err != nil {
					log.Printf("Warning: failed to count active sessions for file %s: %v", fileUUID, err)
				}

				if activeSessions == 0 {
					// 没有活跃会话，检查目录是否过期
					if info.ModTime().Before(cutoffTime) {
						shouldClean = true
						log.Printf("Orphaned chunk dir found (no active sessions): fileUUID=%s", fileUUID)
					}
				} else {
					// 有活跃会话，不清理
					log.Printf("Chunk dir has active sessions, skipping: fileUUID=%s, activeSessions=%d", fileUUID, activeSessions)
				}
			}
		} else {
			// 其他数据库错误，跳过
			log.Printf("Warning: failed to query file %s: %v", fileUUID, err)
			continue
		}

		// 执行清理
		if shouldClean {
			if err := os.RemoveAll(dirPath); err != nil {
				log.Printf("Failed to remove orphaned chunk directory %s: %v", dirPath, err)
			} else {
				cleanedCount++
				log.Printf("Orphaned chunk directory cleaned: %s", dirPath)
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

// IsCleaning 检查是否正在执行清理任务
func (s *LifecycleService) IsCleaning() bool {
	// 尝试获取锁来判断是否正在清理
	if s.cleanupLock.TryLock() {
		s.cleanupLock.Unlock()
		return false
	}
	return true
}
