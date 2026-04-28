// Package service 提供核心业务服务
package service

import (
	"bytes"
	"distributed-file-storage/internal/config"
	"distributed-file-storage/internal/model"
	"distributed-file-storage/pkg/utils"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"gorm.io/gorm"
)

// StorageService 文件存储服务
// 负责文件的分片存储、合并、校验等核心功能
type StorageService struct {
	db        *gorm.DB
	config    *config.StorageConfig
	uploadSvc *UploadService
}

// NewStorageService 创建存储服务实例
func NewStorageService(db *gorm.DB, cfg *config.StorageConfig) *StorageService {
	return &StorageService{
		db:     db,
		config: cfg,
	}
}

// SetUploadService 设置上传服务引用
func (s *StorageService) SetUploadService(uploadSvc *UploadService) {
	s.uploadSvc = uploadSvc
}

// InitUpload 初始化文件上传
// 创建文件记录和分片记录，返回文件UUID供后续上传使用
// 参数:
//   - originalName: 原始文件名
//   - fileSize: 文件总大小
//   - fileHash: 文件完整哈希（可选，用于去重）
//   - userID: 上传用户ID
//   - expireHours: 过期时间（小时，0表示永不过期）
func (s *StorageService) InitUpload(originalName string, fileSize int64, fileHash string, userID uint, expireHours int) (*model.File, error) {
	// 检查文件去重
	if fileHash != "" {
		existingFile, err := s.FindDuplicateFile(fileHash, fileSize)
		if err == nil && existingFile != nil {
			// 找到重复文件，增加引用计数
			if err := s.db.Model(existingFile).Update("reference_count", gorm.Expr("reference_count + 1")).Error; err != nil {
				log.Printf("Failed to update reference count: %v", err)
			}
			return existingFile, nil
		}
	}

	// 计算分片数量
	chunkCount := utils.CalculateChunkCount(fileSize, s.config.ChunkSize)
	if chunkCount == 0 {
		return nil, errors.New("invalid file size or chunk size")
	}

	// 生成文件UUID
	fileUUID := utils.GenerateUUID()

	// 生成存储文件名（使用UUID避免重名）
	ext := utils.GetFileExtension(originalName)
	fileName := fileUUID
	if ext != "" {
		fileName = fmt.Sprintf("%s.%s", fileUUID, ext)
	}

	// 创建文件记录
	file := &model.File{
		FileUUID:       fileUUID,
		FileName:       fileName,
		OriginalName:   originalName,
		FileSize:       fileSize,
		FileHash:       fileHash,
		MimeType:       utils.GetMimeType(originalName),
		Status:         model.StatusUploading,
		TotalChunks:    chunkCount,
		UploadedChunks: 0,
		StoragePath:    filepath.Join(s.config.FilePath, fileName),
		OwnerID:        userID,
		IsPublic:       false,
		ReferenceCount: 1,
	}

	// 设置过期时间
	if expireHours > 0 {
		expireAt := time.Now().Add(time.Duration(expireHours) * time.Hour)
		file.ExpireAt = &expireAt
	}

	// 开启事务
	tx := s.db.Begin()
	if tx.Error != nil {
		return nil, tx.Error
	}

	// 创建文件记录
	if err := tx.Create(file).Error; err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("failed to create file record: %w", err)
	}

	// 创建分片记录
	chunks := make([]model.Chunk, 0, chunkCount)
	for i := 0; i < chunkCount; i++ {
		start, end := utils.GetChunkRange(i, s.config.ChunkSize, fileSize)
		chunkSize := end - start + 1

		chunk := model.Chunk{
			FileID:     file.ID,
			ChunkIndex: i,
			ChunkSize:  chunkSize,
			ChunkHash:  "", // 上传后再计算
			StoragePath: filepath.Join(
				s.config.ChunkPath,
				fileUUID,
				fmt.Sprintf("%s_%d.part", fileUUID, i),
			),
			Status: model.ChunkPending,
		}
		chunks = append(chunks, chunk)
	}

	if len(chunks) > 0 {
		if err := tx.Create(&chunks).Error; err != nil {
			tx.Rollback()
			return nil, fmt.Errorf("failed to create chunk records: %w", err)
		}
	}

	// 创建分片存储目录
	chunkDir := filepath.Join(s.config.ChunkPath, fileUUID)
	if err := utils.EnsureDir(chunkDir); err != nil {
		tx.Rollback()
		return nil, fmt.Errorf("failed to create chunk directory: %w", err)
	}

	if err := tx.Commit().Error; err != nil {
		return nil, err
	}

	log.Printf("File upload initialized: fileUUID=%s, originalName=%s, totalChunks=%d",
		fileUUID, originalName, chunkCount)

	return file, nil
}

// UploadChunk 上传单个分片
// 参数:
//   - fileUUID: 文件UUID
//   - chunkIndex: 分片索引
//   - reader: 分片数据读取器
//   - expectedHash: 期望的分片哈希（可选，用于校验）
func (s *StorageService) UploadChunk(fileUUID string, chunkIndex int, reader io.Reader, expectedHash string) error {
	// 查找文件记录
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return errors.New("file not found")
		}
		return err
	}

	// 检查文件状态
	if file.Status != model.StatusUploading {
		return errors.New("file is not in uploading status")
	}

	// 检查分片索引有效性
	if chunkIndex < 0 || chunkIndex >= file.TotalChunks {
		return errors.New("invalid chunk index")
	}

	// 查找分片记录
	var chunk model.Chunk
	if err := s.db.Where("file_id = ? AND chunk_index = ?", file.ID, chunkIndex).First(&chunk).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return errors.New("chunk not found")
		}
		return err
	}

	// 确保分片目录存在
	chunkDir := filepath.Dir(chunk.StoragePath)
	if err := utils.EnsureDir(chunkDir); err != nil {
		return fmt.Errorf("failed to ensure chunk directory: %w", err)
	}

	// 创建临时文件写入分片数据
	tempPath := chunk.StoragePath + ".tmp"
	tempFile, err := os.Create(tempPath)
	if err != nil {
		return fmt.Errorf("failed to create temp chunk file: %w", err)
	}

	// 写入并计算哈希
	var chunkData []byte
	chunkData, err = io.ReadAll(reader)
	if err != nil {
		tempFile.Close()
		os.Remove(tempPath)
		return fmt.Errorf("failed to read chunk data: %w", err)
	}

	if _, err := tempFile.Write(chunkData); err != nil {
		tempFile.Close()
		os.Remove(tempPath)
		return fmt.Errorf("failed to write chunk data: %w", err)
	}

	tempFile.Close()

	// 计算分片哈希
	actualHash := utils.CalculateSHA256(chunkData)

	// 验证哈希（如果提供了期望的哈希）
	if expectedHash != "" && actualHash != expectedHash {
		os.Remove(tempPath)
		return errors.New("chunk hash verification failed")
	}

	// 重命名临时文件为最终文件
	if err := os.Rename(tempPath, chunk.StoragePath); err != nil {
		os.Remove(tempPath)
		return fmt.Errorf("failed to finalize chunk file: %w", err)
	}

	now := time.Now()
	// 更新分片记录
	if err := s.db.Model(&chunk).Updates(map[string]interface{}{
		"chunk_hash":  actualHash,
		"status":      model.ChunkUploaded,
		"uploaded_at": &now,
	}).Error; err != nil {
		return fmt.Errorf("failed to update chunk record: %w", err)
	}

	// 更新文件的已上传分片计数
	if err := s.db.Model(&file).Update("uploaded_chunks", gorm.Expr("uploaded_chunks + 1")).Error; err != nil {
		log.Printf("Warning: failed to update uploaded_chunks count: %v", err)
	}

	log.Printf("Chunk uploaded: fileUUID=%s, chunkIndex=%d, hash=%s",
		fileUUID, chunkIndex, actualHash)

	return nil
}

// GetUploadProgress 获取上传进度
func (s *StorageService) GetUploadProgress(fileUUID string) (int, int, []int, error) {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return 0, 0, nil, errors.New("file not found")
		}
		return 0, 0, nil, err
	}

	// 获取已上传的分片索引
	var uploadedChunks []model.Chunk
	if err := s.db.Where("file_id = ? AND status != ?", file.ID, model.ChunkPending).
		Order("chunk_index").Find(&uploadedChunks).Error; err != nil {
		return 0, 0, nil, err
	}

	uploadedIndices := make([]int, 0, len(uploadedChunks))
	for _, chunk := range uploadedChunks {
		uploadedIndices = append(uploadedIndices, chunk.ChunkIndex)
	}

	return file.UploadedChunks, file.TotalChunks, uploadedIndices, nil
}

// CompleteUpload 完成文件上传
// 合并所有分片并进行完整性校验
func (s *StorageService) CompleteUpload(fileUUID string) (*model.File, error) {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errors.New("file not found")
		}
		return nil, err
	}

	// 检查所有分片是否都已上传
	if file.UploadedChunks < file.TotalChunks {
		return nil, fmt.Errorf("not all chunks uploaded: %d/%d", file.UploadedChunks, file.TotalChunks)
	}

	// 检查文件状态
	if file.Status == model.StatusCompleted {
		return &file, nil
	}

	// 合并分片
	if err := s.mergeChunks(&file); err != nil {
		s.db.Model(&file).Update("status", model.StatusFailed)
		return nil, fmt.Errorf("failed to merge chunks: %w", err)
	}

	// 校验文件完整性
	if err := s.verifyFileIntegrity(&file); err != nil {
		s.db.Model(&file).Update("status", model.StatusFailed)
		return nil, fmt.Errorf("file integrity verification failed: %w", err)
	}

	// 更新文件状态
	now := time.Now()
	if err := s.db.Model(&file).Updates(map[string]interface{}{
		"status":           model.StatusCompleted,
		"last_accessed_at": &now,
	}).Error; err != nil {
		return nil, fmt.Errorf("failed to update file status: %w", err)
	}

	// 清理分片文件（异步）
	go s.cleanupChunks(fileUUID)

	log.Printf("File upload completed: fileUUID=%s, originalName=%s, size=%d",
		fileUUID, file.OriginalName, file.FileSize)

	return &file, nil
}

// mergeChunks 合并所有分片到目标文件
func (s *StorageService) mergeChunks(file *model.File) error {
	// 确保目标目录存在
	targetDir := filepath.Dir(file.StoragePath)
	if err := utils.EnsureDir(targetDir); err != nil {
		return fmt.Errorf("failed to ensure target directory: %w", err)
	}

	// 创建目标文件
	targetFile, err := os.Create(file.StoragePath)
	if err != nil {
		return fmt.Errorf("failed to create target file: %w", err)
	}
	defer targetFile.Close()

	// 按顺序合并分片
	for i := 0; i < file.TotalChunks; i++ {
		var chunk model.Chunk
		if err := s.db.Where("file_id = ? AND chunk_index = ?", file.ID, i).First(&chunk).Error; err != nil {
			return fmt.Errorf("failed to find chunk %d: %w", i, err)
		}

		// 打开分片文件
		chunkFile, err := os.Open(chunk.StoragePath)
		if err != nil {
			return fmt.Errorf("failed to open chunk file %d: %w", i, err)
		}

		// 复制到目标文件
		if _, err := io.Copy(targetFile, chunkFile); err != nil {
			chunkFile.Close()
			return fmt.Errorf("failed to copy chunk %d: %w", i, err)
		}

		chunkFile.Close()
	}

	// 同步到磁盘
	if err := targetFile.Sync(); err != nil {
		log.Printf("Warning: failed to sync file: %v", err)
	}

	return nil
}

// verifyFileIntegrity 验证文件完整性
// 计算合并后文件的哈希并与预期值比较
func (s *StorageService) verifyFileIntegrity(file *model.File) error {
	// 检查文件是否存在
	if !utils.PathExists(file.StoragePath) {
		return errors.New("merged file not found")
	}

	// 检查文件大小
	fileInfo, err := os.Stat(file.StoragePath)
	if err != nil {
		return fmt.Errorf("failed to stat merged file: %w", err)
	}

	if fileInfo.Size() != file.FileSize {
		return fmt.Errorf("file size mismatch: expected %d, actual %d", file.FileSize, fileInfo.Size())
	}

	// 如果有预期的文件哈希，进行校验
	if file.FileHash != "" {
		actualHash, err := utils.FileHash(file.StoragePath, "sha256")
		if err != nil {
			return fmt.Errorf("failed to calculate file hash: %w", err)
		}

		if actualHash != file.FileHash {
			return fmt.Errorf("file hash mismatch: expected %s, actual %s", file.FileHash, actualHash)
		}
	} else {
		// 如果没有预期哈希，计算并保存
		actualHash, err := utils.FileHash(file.StoragePath, "sha256")
		if err == nil {
			s.db.Model(file).Update("file_hash", actualHash)
		}
	}

	return nil
}

// cleanupChunks 清理分片文件
func (s *StorageService) cleanupChunks(fileUUID string) {
	chunkDir := filepath.Join(s.config.ChunkPath, fileUUID)
	if utils.PathExists(chunkDir) {
		if err := os.RemoveAll(chunkDir); err != nil {
			log.Printf("Warning: failed to cleanup chunk directory %s: %v", chunkDir, err)
		} else {
			log.Printf("Chunk directory cleaned: %s", chunkDir)
		}
	}
}

// FindDuplicateFile 查找重复文件
// 基于文件哈希和大小进行去重
func (s *StorageService) FindDuplicateFile(fileHash string, fileSize int64) (*model.File, error) {
	var file model.File
	err := s.db.Where("file_hash = ? AND file_size = ? AND status = ?",
		fileHash, fileSize, model.StatusCompleted).First(&file).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}

	return &file, nil
}

// GetFileByUUID 根据UUID获取文件信息
func (s *StorageService) GetFileByUUID(fileUUID string) (*model.File, error) {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errors.New("file not found")
		}
		return nil, err
	}
	return &file, nil
}

// GetFileForDownload 获取用于下载的文件
// 同时更新访问时间和下载计数
func (s *StorageService) GetFileForDownload(fileUUID string) (*model.File, error) {
	file, err := s.GetFileByUUID(fileUUID)
	if err != nil {
		return nil, err
	}

	// 检查文件状态
	if file.Status != model.StatusCompleted {
		return nil, errors.New("file is not available for download")
	}

	// 检查是否过期
	if file.IsExpired() {
		return nil, errors.New("file has expired")
	}

	// 更新访问统计
	now := time.Now()
	s.db.Model(file).Updates(map[string]interface{}{
		"last_accessed_at": &now,
		"download_count":   gorm.Expr("download_count + 1"),
	})

	return file, nil
}

// DeleteFile 删除文件
// 会减少引用计数，当引用计数为0时才真正删除物理文件
func (s *StorageService) DeleteFile(fileUUID string, userID uint, isAdmin bool) error {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return errors.New("file not found")
		}
		return err
	}

	// 检查权限
	if !isAdmin && file.OwnerID != userID {
		return errors.New("permission denied")
	}

	// 减少引用计数
	var newRefCount int
	if err := s.db.Model(&file).Update("reference_count", gorm.Expr("reference_count - 1")).Error; err != nil {
		return err
	}

	// 重新获取引用计数
	s.db.Model(&file).Select("reference_count").Scan(&newRefCount)

	// 如果引用计数为0，删除物理文件
	if newRefCount <= 0 {
		// 删除文件记录
		if err := s.db.Delete(&file).Error; err != nil {
			return err
		}

		// 删除物理文件
		if utils.PathExists(file.StoragePath) {
			if err := os.Remove(file.StoragePath); err != nil {
				log.Printf("Warning: failed to delete physical file: %v", err)
			}
		}

		// 清理分片目录（如果存在）
		chunkDir := filepath.Join(s.config.ChunkPath, fileUUID)
		if utils.PathExists(chunkDir) {
			os.RemoveAll(chunkDir)
		}

		log.Printf("File deleted: fileUUID=%s", fileUUID)
	} else {
		log.Printf("File reference decreased: fileUUID=%s, remaining references=%d", fileUUID, newRefCount)
	}

	return nil
}

// ListFiles 列出用户的文件
func (s *StorageService) ListFiles(userID uint, isAdmin bool, offset, limit int) ([]model.File, int64, error) {
	var files []model.File
	var total int64

	query := s.db.Model(&model.File{})
	if !isAdmin {
		query = query.Where("owner_id = ?", userID)
	}

	// 统计总数
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 查询数据
	if err := query.Order("created_at DESC").
		Offset(offset).Limit(limit).
		Find(&files).Error; err != nil {
		return nil, 0, err
	}

	return files, total, nil
}

// SetFilePublic 设置文件公开/私有
func (s *StorageService) SetFilePublic(fileUUID string, isPublic bool, userID uint, isAdmin bool) error {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return errors.New("file not found")
		}
		return err
	}

	// 检查权限
	if !isAdmin && file.OwnerID != userID {
		return errors.New("permission denied")
	}

	return s.db.Model(&file).Update("is_public", isPublic).Error
}

// GetMissingChunks 获取缺失的分片索引
// 用于断点续传时确定需要重传的分片
func (s *StorageService) GetMissingChunks(fileUUID string) ([]int, error) {
	var file model.File
	if err := s.db.Where("file_uuid = ?", fileUUID).First(&file).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errors.New("file not found")
		}
		return nil, err
	}

	// 获取所有已上传的分片索引
	var uploadedIndices []int
	if err := s.db.Model(&model.Chunk{}).
		Where("file_id = ? AND status = ?", file.ID, model.ChunkUploaded).
		Pluck("chunk_index", &uploadedIndices).Error; err != nil {
		return nil, err
	}

	// 创建已上传索引的map用于快速查找
	uploadedMap := make(map[int]bool)
	for _, idx := range uploadedIndices {
		uploadedMap[idx] = true
	}

	// 找出缺失的分片
	var missingIndices []int
	for i := 0; i < file.TotalChunks; i++ {
		if !uploadedMap[i] {
			missingIndices = append(missingIndices, i)
		}
	}

	return missingIndices, nil
}

// BatchUploadChunks 并发批量上传分片
// 使用协程池并发上传多个分片
func (s *StorageService) BatchUploadChunks(fileUUID string, chunksData map[int][]byte, maxConcurrency int) error {
	if maxConcurrency <= 0 {
		maxConcurrency = s.config.MaxConcurrentChunks
	}

	var wg sync.WaitGroup
	errChan := make(chan error, len(chunksData))
	semaphore := make(chan struct{}, maxConcurrency)

	for index, data := range chunksData {
		wg.Add(1)
		semaphore <- struct{}{} // 获取信号量

		go func(idx int, chunkData []byte) {
			defer wg.Done()
			defer func() { <-semaphore }() // 释放信号量

			// 使用 bytes.Reader 包装数据
			reader := bytes.NewReader(chunkData)

			if err := s.UploadChunk(fileUUID, idx, reader, ""); err != nil {
				errChan <- fmt.Errorf("chunk %d upload failed: %w", idx, err)
			}
		}(index, data)
	}

	wg.Wait()
	close(errChan)

	// 收集错误
	var errors []error
	for err := range errChan {
		errors = append(errors, err)
	}

	if len(errors) > 0 {
		return fmt.Errorf("%d chunks failed to upload", len(errors))
	}

	return nil
}
