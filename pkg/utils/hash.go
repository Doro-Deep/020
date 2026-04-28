// Package utils 提供通用工具函数
package utils

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// GenerateUUID 生成唯一标识符
func GenerateUUID() string {
	return uuid.New().String()
}

// CalculateSHA256 计算数据的 SHA-256 哈希值
func CalculateSHA256(data []byte) string {
	h := sha256.New()
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// CalculateMD5 计算数据的 MD5 哈希值
func CalculateMD5(data []byte) string {
	h := md5.New()
	h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// FileHash 计算文件的哈希值
// filePath: 文件路径
// algorithm: 哈希算法，支持 "sha256" 和 "md5"
func FileHash(filePath string, algorithm string) (string, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return "", err
	}
	defer file.Close()

	var h io.Writer
	switch algorithm {
	case "md5":
		h = md5.New()
	default:
		h = sha256.New()
	}

	if _, err := io.Copy(h, file); err != nil {
		return "", err
	}

	switch algorithm {
	case "md5":
		return hex.EncodeToString(h.(*md5.Hash).Sum(nil)), nil
	default:
		return hex.EncodeToString(h.(*sha256.Hash).Sum(nil)), nil
	}
}

// GetMimeType 获取文件的 MIME 类型
func GetMimeType(filename string) string {
	ext := filepath.Ext(filename)
	mimeType := mime.TypeByExtension(ext)
	if mimeType == "" {
		return "application/octet-stream"
	}
	return mimeType
}

// CalculateChunkCount 计算分片数量
// fileSize: 文件大小（字节）
// chunkSize: 每个分片的大小（字节）
func CalculateChunkCount(fileSize int64, chunkSize int64) int {
	if fileSize <= 0 || chunkSize <= 0 {
		return 0
	}
	count := int(fileSize / chunkSize)
	if fileSize%chunkSize != 0 {
		count++
	}
	return count
}

// GetChunkRange 获取指定分片的字节范围
// index: 分片索引（从0开始）
// chunkSize: 分片大小
// fileSize: 文件总大小
// 返回: startOffset, endOffset（包含）
func GetChunkRange(index int, chunkSize int64, fileSize int64) (int64, int64) {
	start := int64(index) * chunkSize
	end := start + chunkSize - 1
	if end >= fileSize {
		end = fileSize - 1
	}
	return start, end
}

// EnsureDir 确保目录存在，如果不存在则创建
func EnsureDir(dirPath string) error {
	if _, err := os.Stat(dirPath); os.IsNotExist(err) {
		return os.MkdirAll(dirPath, 0755)
	}
	return nil
}

// PathExists 检查路径是否存在
func PathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// IsDir 检查路径是否是目录
func IsDir(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}

// FormatFileSize 格式化文件大小为可读字符串
func FormatFileSize(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB",
		float64(size)/float64(div), "KMGTPE"[exp])
}

// GetFileExtension 获取文件扩展名（不含点号）
func GetFileExtension(filename string) string {
	ext := filepath.Ext(filename)
	if len(ext) > 1 {
		return ext[1:]
	}
	return ""
}
