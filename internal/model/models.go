// Package model 定义数据模型和数据库操作
package model

import (
	"time"

	"gorm.io/gorm"
)

// UserRole 用户角色类型
type UserRole string

const (
	// RoleAdmin 管理员角色，拥有所有权限
	RoleAdmin UserRole = "admin"
	// RoleUser 普通用户角色，拥有基本的上传下载权限
	RoleUser UserRole = "user"
	// RoleGuest 访客角色，只有只读权限
	RoleGuest UserRole = "guest"
)

// FileStatus 文件状态
type FileStatus string

const (
	// StatusUploading 上传中
	StatusUploading FileStatus = "uploading"
	// StatusCompleted 上传完成
	StatusCompleted FileStatus = "completed"
	// StatusFailed 上传失败
	StatusFailed FileStatus = "failed"
	// StatusExpired 已过期
	StatusExpired FileStatus = "expired"
)

// ChunkStatus 分片状态
type ChunkStatus string

const (
	// ChunkPending 待上传
	ChunkPending ChunkStatus = "pending"
	// ChunkUploaded 已上传
	ChunkUploaded ChunkStatus = "uploaded"
	// ChunkVerified 已验证
	ChunkVerified ChunkStatus = "verified"
)

// User 用户模型
// 存储用户信息和权限配置
type User struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	Username     string         `gorm:"uniqueIndex;size:50;not null" json:"username"`
	PasswordHash string         `gorm:"size:255;not null" json:"-"`
	Role         UserRole       `gorm:"size:20;not null;default:'user'" json:"role"`
	Email        string         `gorm:"size:100" json:"email,omitempty"`
	IsActive     bool           `gorm:"default:true" json:"is_active"`
	LastLoginAt  *time.Time     `json:"last_login_at,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`

	// 关联
	Files []File `gorm:"foreignKey:OwnerID" json:"-"`
}

// File 文件模型
// 存储文件元数据信息
type File struct {
	ID              uint           `gorm:"primaryKey" json:"id"`
	FileUUID        string         `gorm:"uniqueIndex;size:36;not null" json:"file_uuid"`
	FileName        string         `gorm:"size:255;not null" json:"file_name"`
	OriginalName    string         `gorm:"size:255;not null" json:"original_name"`
	FileSize        int64          `gorm:"not null" json:"file_size"`
	FileHash        string         `gorm:"size:64;index" json:"file_hash"` // SHA-256
	MimeType        string         `gorm:"size:100" json:"mime_type"`
	Status          FileStatus     `gorm:"size:20;not null;default:'uploading'" json:"status"`
	TotalChunks     int            `gorm:"not null" json:"total_chunks"`
	UploadedChunks  int            `gorm:"default:0" json:"uploaded_chunks"`
	StoragePath     string         `gorm:"size:500" json:"-"`

	// 权限控制
	OwnerID         uint           `gorm:"not null;index" json:"owner_id"`
	IsPublic        bool           `gorm:"default:false" json:"is_public"`
	AccessPassword  string         `gorm:"size:255" json:"-"` // 访问密码（加密存储）

	// 生命周期管理
	ExpireAt        *time.Time     `json:"expire_at,omitempty"`
	LastAccessedAt  *time.Time     `json:"last_accessed_at,omitempty"`
	DownloadCount   int64          `gorm:"default:0" json:"download_count"`

	// 去重相关
	ReferenceCount  int            `gorm:"default:1" json:"reference_count"` // 引用计数

	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`

	// 关联
	Owner   User   `gorm:"foreignKey:OwnerID" json:"-"`
	Chunks  []Chunk `gorm:"foreignKey:FileID" json:"-"`
}

// Chunk 分片模型
// 存储文件分片信息
type Chunk struct {
	ID          uint           `gorm:"primaryKey" json:"id"`
	FileID      uint           `gorm:"not null;index:idx_file_chunk,unique" json:"file_id"`
	ChunkIndex  int            `gorm:"not null;index:idx_file_chunk,unique" json:"chunk_index"`
	ChunkSize   int64          `gorm:"not null" json:"chunk_size"`
	ChunkHash   string         `gorm:"size:64;not null" json:"chunk_hash"`
	StoragePath string         `gorm:"size:500;not null" json:"-"`
	Status      ChunkStatus    `gorm:"size:20;not null;default:'pending'" json:"status"`
	UploadedAt  *time.Time     `json:"uploaded_at,omitempty"`

	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	DeletedAt   gorm.DeletedAt `gorm:"index" json:"-"`
}

// UploadSession 上传会话模型
// 用于断点续传，记录上传进度
type UploadSession struct {
	ID             uint           `gorm:"primaryKey" json:"id"`
	SessionID      string         `gorm:"uniqueIndex;size:36;not null" json:"session_id"`
	FileID         uint           `gorm:"not null;index" json:"file_id"`
	UserID         uint           `gorm:"not null;index" json:"user_id"`
	LastChunkIndex int            `gorm:"default:-1" json:"last_chunk_index"` // 最后一个成功上传的分片索引
	Checkpoint     string         `gorm:"type:text" json:"-"` // JSON 格式的检查点数据
	ExpireAt       time.Time      `json:"expire_at"`

	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
	DeletedAt      gorm.DeletedAt `gorm:"index" json:"-"`
}

// FileAccessLog 文件访问日志
// 记录文件的访问历史，用于审计
type FileAccessLog struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	FileID    uint      `gorm:"not null;index" json:"file_id"`
	UserID    *uint     `gorm:"index" json:"user_id,omitempty"`
	Action    string    `gorm:"size:50;not null" json:"action"` // upload, download, delete, update
	IPAddress string    `gorm:"size:50" json:"ip_address"`
	UserAgent string    `gorm:"size:255" json:"user_agent"`
	Success   bool      `gorm:"default:true" json:"success"`
	ErrorMsg  string    `gorm:"size:500" json:"error_msg,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Permission 权限模板
// 定义细粒度的权限控制
type Permission struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	Name        string `gorm:"uniqueIndex;size:100;not null" json:"name"`
	Description string `gorm:"size:255" json:"description"`

	// 权限位
	CanUpload   bool `gorm:"default:true" json:"can_upload"`
	CanDownload bool `gorm:"default:true" json:"can_download"`
	CanDelete   bool `gorm:"default:false" json:"can_delete"`
	CanShare    bool `gorm:"default:false" json:"can_share"`
	CanManage   bool `gorm:"default:false" json:"can_manage"`
}

// UserPermission 用户权限关联
type UserPermission struct {
	ID           uint `gorm:"primaryKey"`
	UserID       uint `gorm:"not null;uniqueIndex:idx_user_perm"`
	PermissionID uint `gorm:"not null;uniqueIndex:idx_user_perm"`
}

// HasPermission 检查用户是否有指定权限
func (u *User) HasPermission(perm string) bool {
	// 管理员拥有所有权限
	if u.Role == RoleAdmin {
		return true
	}

	// 根据角色分配基本权限
	switch u.Role {
	case RoleUser:
		return perm == "upload" || perm == "download" || perm == "delete_own"
	case RoleGuest:
		return perm == "download"
	default:
		return false
	}
}

// IsExpired 检查文件是否已过期
func (f *File) IsExpired() bool {
	if f.ExpireAt == nil {
		return false
	}
	return time.Now().After(*f.ExpireAt)
}

// IsUploadComplete 检查文件是否上传完成
func (f *File) IsUploadComplete() bool {
	return f.UploadedChunks >= f.TotalChunks && f.Status == StatusCompleted
}

// CanAccess 检查用户是否可以访问该文件
func (f *File) CanAccess(user *User) bool {
	// 公开文件任何人都可以访问
	if f.IsPublic {
		return true
	}

	// 文件所有者可以访问
	if user != nil && user.ID == f.OwnerID {
		return true
	}

	// 管理员可以访问所有文件
	if user != nil && user.Role == RoleAdmin {
		return true
	}

	return false
}
