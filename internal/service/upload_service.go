package service

import (
	"distributed-file-storage/internal/config"
	"distributed-file-storage/internal/model"
	"distributed-file-storage/pkg/utils"
	"errors"
	"fmt"
	"io"
	"log"
	"time"

	"gorm.io/gorm"
)

// UploadService 上传服务
// 负责管理上传会话、断点续传、并发控制
type UploadService struct {
	db            *gorm.DB
	config        *config.StorageConfig
	storageSvc    *StorageService
}

// NewUploadService 创建上传服务实例
func NewUploadService(db *gorm.DB, cfg *config.StorageConfig) *UploadService {
	return &UploadService{
		db:     db,
		config: cfg,
	}
}

// SetStorageService 设置存储服务引用
func (s *UploadService) SetStorageService(storageSvc *StorageService) {
	s.storageSvc = storageSvc
}

// CreateUploadSession 创建上传会话
// 用于断点续传，记录上传进度
func (s *UploadService) CreateUploadSession(fileID uint, userID uint, expireHours int) (*model.UploadSession, error) {
	sessionID := utils.GenerateUUID()

	// 设置过期时间（默认7天）
	if expireHours <= 0 {
		expireHours = 7 * 24
	}
	expireAt := time.Now().Add(time.Duration(expireHours) * time.Hour)

	session := &model.UploadSession{
		SessionID:      sessionID,
		FileID:         fileID,
		UserID:         userID,
		LastChunkIndex: -1,
		ExpireAt:       expireAt,
	}

	if err := s.db.Create(session).Error; err != nil {
		return nil, fmt.Errorf("failed to create upload session: %w", err)
	}

	log.Printf("Upload session created: sessionID=%s, fileID=%d", sessionID, fileID)
	return session, nil
}

// GetUploadSession 获取上传会话
func (s *UploadService) GetUploadSession(sessionID string) (*model.UploadSession, error) {
	var session model.UploadSession
	if err := s.db.Where("session_id = ?", sessionID).First(&session).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errors.New("upload session not found")
		}
		return nil, err
	}

	// 检查是否过期
	if time.Now().After(session.ExpireAt) {
		return nil, errors.New("upload session has expired")
	}

	return &session, nil
}

// UpdateUploadProgress 更新上传进度
func (s *UploadService) UpdateUploadProgress(sessionID string, lastChunkIndex int) error {
	var session model.UploadSession
	if err := s.db.Where("session_id = ?", sessionID).First(&session).Error; err != nil {
		return err
	}

	// 只更新更大的分片索引
	if lastChunkIndex > session.LastChunkIndex {
		return s.db.Model(&session).Update("last_chunk_index", lastChunkIndex).Error
	}

	return nil
}

// ResumeUpload 恢复上传（断点续传）
// 返回已上传的分片索引列表，以及需要继续上传的分片索引
func (s *UploadService) ResumeUpload(sessionID string) ([]int, []int, error) {
	session, err := s.GetUploadSession(sessionID)
	if err != nil {
		return nil, nil, err
	}

	// 获取文件信息
	var file model.File
	if err := s.db.First(&file, session.FileID).Error; err != nil {
		return nil, nil, errors.New("file not found for this session")
	}

	// 获取已上传的分片
	var uploadedChunks []model.Chunk
	if err := s.db.Where("file_id = ? AND status = ?", file.ID, model.ChunkUploaded).
		Order("chunk_index").Find(&uploadedChunks).Error; err != nil {
		return nil, nil, err
	}

	uploadedIndices := make([]int, 0, len(uploadedChunks))
	uploadedMap := make(map[int]bool)
	for _, chunk := range uploadedChunks {
		uploadedIndices = append(uploadedIndices, chunk.ChunkIndex)
		uploadedMap[chunk.ChunkIndex] = true
	}

	// 计算缺失的分片
	missingIndices := make([]int, 0)
	for i := 0; i < file.TotalChunks; i++ {
		if !uploadedMap[i] {
			missingIndices = append(missingIndices, i)
		}
	}

	log.Printf("Resume upload: sessionID=%s, uploaded=%d, missing=%d",
		sessionID, len(uploadedIndices), len(missingIndices))

	return uploadedIndices, missingIndices, nil
}

// UploadChunkWithSession 使用会话上传分片
// 支持断点续传的分片上传
func (s *UploadService) UploadChunkWithSession(sessionID string, chunkIndex int, reader io.Reader, expectedHash string) error {
	session, err := s.GetUploadSession(sessionID)
	if err != nil {
		return err
	}

	// 获取文件信息
	var file model.File
	if err := s.db.First(&file, session.FileID).Error; err != nil {
		return errors.New("file not found")
	}

	// 使用存储服务上传分片
	if err := s.storageSvc.UploadChunk(file.FileUUID, chunkIndex, reader, expectedHash); err != nil {
		return err
	}

	// 更新会话进度
	if err := s.UpdateUploadProgress(sessionID, chunkIndex); err != nil {
		log.Printf("Warning: failed to update upload progress: %v", err)
	}

	return nil
}

// CompleteUploadWithSession 使用会话完成上传
func (s *UploadService) CompleteUploadWithSession(sessionID string) (*model.File, error) {
	session, err := s.GetUploadSession(sessionID)
	if err != nil {
		return nil, err
	}

	// 获取文件信息
	var file model.File
	if err := s.db.First(&file, session.FileID).Error; err != nil {
		return nil, errors.New("file not found")
	}

	// 完成上传
	completedFile, err := s.storageSvc.CompleteUpload(file.FileUUID)
	if err != nil {
		return nil, err
	}

	// 删除会话
	s.db.Delete(&session)

	log.Printf("Upload completed via session: sessionID=%s, fileUUID=%s", sessionID, file.FileUUID)
	return completedFile, nil
}

// CleanupExpiredSessions 清理过期的上传会话
func (s *UploadService) CleanupExpiredSessions() (int64, error) {
	now := time.Now()

	// 查找过期的会话
	var expiredSessions []model.UploadSession
	if err := s.db.Where("expire_at < ?", now).Find(&expiredSessions).Error; err != nil {
		return 0, err
	}

	if len(expiredSessions) == 0 {
		return 0, nil
	}

	// 清理相关的文件和分片
	for _, session := range expiredSessions {
		// 检查文件状态，如果是上传中且没有其他会话引用，则删除
		var file model.File
		if err := s.db.First(&file, session.FileID).Error; err == nil {
			if file.Status == model.StatusUploading {
				// 检查是否有其他活跃会话
				var activeSessions int64
				s.db.Model(&model.UploadSession{}).
					Where("file_id = ? AND expire_at > ?", file.ID, now).
					Count(&activeSessions)

				if activeSessions == 0 {
					// 没有活跃会话，删除文件和分片
					s.storageSvc.DeleteFile(file.FileUUID, file.OwnerID, true)
					log.Printf("Cleaned up incomplete upload: fileUUID=%s", file.FileUUID)
				}
			}
		}
	}

	// 删除过期会话
	result := s.db.Where("expire_at < ?", now).Delete(&model.UploadSession{})
	if result.Error != nil {
		return 0, result.Error
	}

	log.Printf("Cleaned up %d expired upload sessions", result.RowsAffected)
	return result.RowsAffected, nil
}

// GetUploadStatus 获取上传状态
func (s *UploadService) GetUploadStatus(sessionID string) (map[string]interface{}, error) {
	session, err := s.GetUploadSession(sessionID)
	if err != nil {
		return nil, err
	}

	var file model.File
	if err := s.db.First(&file, session.FileID).Error; err != nil {
		return nil, errors.New("file not found")
	}

	// 获取已上传的分片索引
	var uploadedIndices []int
	s.db.Model(&model.Chunk{}).
		Where("file_id = ? AND status = ?", file.ID, model.ChunkUploaded).
		Pluck("chunk_index", &uploadedIndices)

	progress := float64(file.UploadedChunks) / float64(file.TotalChunks) * 100

	status := map[string]interface{}{
		"session_id":       session.SessionID,
		"file_uuid":        file.FileUUID,
		"file_name":        file.OriginalName,
		"total_chunks":     file.TotalChunks,
		"uploaded_chunks":  file.UploadedChunks,
		"progress_percent": fmt.Sprintf("%.1f%%", progress),
		"uploaded_indices": uploadedIndices,
		"last_chunk_index": session.LastChunkIndex,
		"expire_at":        session.ExpireAt,
		"status":           file.Status,
	}

	return status, nil
}
