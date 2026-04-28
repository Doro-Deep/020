package api

import (
	"distributed-file-storage/internal/model"
	"distributed-file-storage/internal/service"
	"distributed-file-storage/pkg/utils"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// AuthHandler 认证相关处理器
type AuthHandler struct {
	authService *service.AuthService
}

// NewAuthHandler 创建认证处理器
func NewAuthHandler(authSvc *service.AuthService) *AuthHandler {
	return &AuthHandler{
		authService: authSvc,
	}
}

// LoginRequest 登录请求
type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// RegisterRequest 注册请求
type RegisterRequest struct {
	Username string `json:"username" binding:"required,min=3,max=50"`
	Password string `json:"password" binding:"required,min=6"`
	Email    string `json:"email"`
}

// Login 用户登录
// @Summary 用户登录
// @Description 使用用户名和密码登录，返回JWT Token
// @Tags 认证
// @Accept json
// @Produce json
// @Param request body LoginRequest true "登录信息"
// @Success 200 {object} gin.H
// @Failure 400 {object} gin.H
// @Failure 401 {object} gin.H
// @Router /api/auth/login [post]
func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	token, user, err := h.authService.Login(req.Username, req.Password)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    401,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"token": token,
			"user": gin.H{
				"id":         user.ID,
				"username":   user.Username,
				"email":      user.Email,
				"role":       user.Role,
				"is_active":  user.IsActive,
				"created_at": user.CreatedAt,
			},
		},
		"message": "登录成功",
	})
}

// Register 用户注册
func (h *AuthHandler) Register(c *gin.Context) {
	var req RegisterRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	user, err := h.authService.Register(req.Username, req.Password, req.Email)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"id":         user.ID,
			"username":   user.Username,
			"email":      user.Email,
			"role":       user.Role,
			"created_at": user.CreatedAt,
		},
		"message": "注册成功",
	})
}

// GetCurrentUserInfo 获取当前用户信息
func (h *AuthHandler) GetCurrentUserInfo(c *gin.Context) {
	user, err := GetCurrentUser(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    401,
			"message": "未登录",
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"id":              user.ID,
			"username":        user.Username,
			"email":           user.Email,
			"role":            user.Role,
			"is_active":       user.IsActive,
			"last_login_at":   user.LastLoginAt,
			"created_at":      user.CreatedAt,
		},
	})
}

// FileHandler 文件相关处理器
type FileHandler struct {
	storageService   *service.StorageService
	uploadService    *service.UploadService
	rateLimitService *service.RateLimitService
}

// NewFileHandler 创建文件处理器
func NewFileHandler(storageSvc *service.StorageService, uploadSvc *service.UploadService, rateLimitSvc *service.RateLimitService) *FileHandler {
	return &FileHandler{
		storageService:   storageSvc,
		uploadService:    uploadSvc,
		rateLimitService: rateLimitSvc,
	}
}

// InitUploadRequest 初始化上传请求
type InitUploadRequest struct {
	FileName    string `json:"file_name" binding:"required"`
	FileSize    int64  `json:"file_size" binding:"required,min=1"`
	FileHash    string `json:"file_hash"`
	ExpireHours int    `json:"expire_hours"`
}

// InitUpload 初始化文件上传
func (h *FileHandler) InitUpload(c *gin.Context) {
	userID, err := GetCurrentUserID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    401,
			"message": "未登录",
		})
		return
	}

	var req InitUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	// 初始化上传
	file, err := h.storageService.InitUpload(req.FileName, req.FileSize, req.FileHash, userID, req.ExpireHours)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "初始化上传失败: " + err.Error(),
		})
		return
	}

	// 创建上传会话
	session, err := h.uploadService.CreateUploadSession(file.ID, userID, 7*24)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "创建上传会话失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"file_uuid":       file.FileUUID,
			"session_id":      session.SessionID,
			"total_chunks":    file.TotalChunks,
			"chunk_size":      5 * 1024 * 1024, // 5MB
			"is_duplicate":    file.ReferenceCount > 1,
			"uploaded_chunks": 0,
		},
		"message": "上传初始化成功",
	})
}

// UploadChunk 上传单个分片
func (h *FileHandler) UploadChunk(c *gin.Context) {
	// 获取参数
	fileUUID := c.PostForm("file_uuid")
	sessionID := c.PostForm("session_id")
	chunkIndexStr := c.PostForm("chunk_index")
	expectedHash := c.PostForm("chunk_hash")

	if fileUUID == "" && sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少 file_uuid 或 session_id 参数",
		})
		return
	}

	chunkIndex, err := strconv.Atoi(chunkIndexStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "无效的分片索引",
		})
		return
	}

	// 获取文件数据
	fileHeader, err := c.FormFile("chunk_data")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少分片数据",
		})
		return
	}

	// 打开文件
	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "读取分片数据失败: " + err.Error(),
		})
		return
	}
	defer file.Close()

	// 应用上传限速
	var reader io.Reader = file
	if h.rateLimitService.IsUploadLimited() {
		reader = h.rateLimitService.LimitUploadReader(reader)
	}

	// 上传分片
	if sessionID != "" {
		// 使用会话上传（支持断点续传）
		err = h.uploadService.UploadChunkWithSession(sessionID, chunkIndex, reader, expectedHash)
	} else {
		err = h.storageService.UploadChunk(fileUUID, chunkIndex, reader, expectedHash)
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "上传分片失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":        200,
		"chunk_index": chunkIndex,
		"message":     "分片上传成功",
	})
}

// GetUploadProgress 获取上传进度
func (h *FileHandler) GetUploadProgress(c *gin.Context) {
	fileUUID := c.Query("file_uuid")
	sessionID := c.Query("session_id")

	var uploaded, total int
	var uploadedIndices []int
	var err error

	if sessionID != "" {
		// 使用会话获取进度
		status, err := h.uploadService.GetUploadStatus(sessionID)
		if err != nil {
			c.JSON(http.StatusNotFound, gin.H{
				"code":    404,
				"message": "上传会话不存在: " + err.Error(),
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"code": 200,
			"data": status,
		})
		return
	}

	if fileUUID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少 file_uuid 或 session_id 参数",
		})
		return
	}

	uploaded, total, uploadedIndices, err = h.storageService.GetUploadProgress(fileUUID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    404,
			"message": "文件不存在: " + err.Error(),
		})
		return
	}

	progress := 0.0
	if total > 0 {
		progress = float64(uploaded) / float64(total) * 100
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"file_uuid":        fileUUID,
			"total_chunks":     total,
			"uploaded_chunks":  uploaded,
			"progress_percent": progress,
			"uploaded_indices": uploadedIndices,
		},
	})
}

// ResumeUpload 恢复上传（断点续传）
func (h *FileHandler) ResumeUpload(c *gin.Context) {
	sessionID := c.Query("session_id")
	if sessionID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少 session_id 参数",
		})
		return
	}

	uploadedIndices, missingIndices, err := h.uploadService.ResumeUpload(sessionID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    404,
			"message": "上传会话不存在或已过期: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"session_id":       sessionID,
			"uploaded_chunks":  len(uploadedIndices),
			"missing_chunks":   len(missingIndices),
			"uploaded_indices": uploadedIndices,
			"missing_indices":  missingIndices,
		},
		"message": "可以继续上传",
	})
}

// CompleteUpload 完成上传
func (h *FileHandler) CompleteUpload(c *gin.Context) {
	fileUUID := c.PostForm("file_uuid")
	sessionID := c.PostForm("session_id")

	var file *model.File
	var err error

	if sessionID != "" {
		file, err = h.uploadService.CompleteUploadWithSession(sessionID)
	} else if fileUUID != "" {
		file, err = h.storageService.CompleteUpload(fileUUID)
	} else {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少 file_uuid 或 session_id 参数",
		})
		return
	}

	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "完成上传失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"file_uuid":    file.FileUUID,
			"file_name":    file.OriginalName,
			"file_size":    file.FileSize,
			"file_hash":    file.FileHash,
			"status":       file.Status,
			"download_url": "/api/files/download/" + file.FileUUID,
		},
		"message": "文件上传完成",
	})
}

// DownloadFile 下载文件
func (h *FileHandler) DownloadFile(c *gin.Context) {
	fileUUID := c.Param("file_uuid")
	if fileUUID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少文件UUID",
		})
		return
	}

	// 获取文件信息
	file, err := h.storageService.GetFileForDownload(fileUUID)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{
			"code":    404,
			"message": "文件不存在或已过期: " + err.Error(),
		})
		return
	}

	// 检查访问权限
	user, _ := GetCurrentUser(c)
	if !file.CanAccess(user) {
		c.JSON(http.StatusForbidden, gin.H{
			"code":    403,
			"message": "无权限访问该文件",
		})
		return
	}

	// 打开文件
	f, err := os.Open(file.StoragePath)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "无法打开文件: " + err.Error(),
		})
		return
	}
	defer f.Close()

	// 应用下载限速
	var reader io.Reader = f
	if h.rateLimitService.IsDownloadLimited() {
		reader = h.rateLimitService.LimitDownloadReader(reader)
	}

	// 设置响应头
	c.Header("Content-Type", file.MimeType)
	c.Header("Content-Length", strconv.FormatInt(file.FileSize, 10))
	c.Header("Content-Disposition", "attachment; filename*=UTF-8''"+file.OriginalName)
	c.Header("Accept-Ranges", "bytes")

	// 支持范围请求
	rangeHeader := c.GetHeader("Range")
	if rangeHeader != "" {
		// 解析范围请求
		// 简化处理：只支持单范围
		rangeParts := strings.SplitN(rangeHeader, "=", 2)
		if len(rangeParts) == 2 {
			byteRange := strings.SplitN(rangeParts[1], "-", 2)
			if len(byteRange) == 2 {
				start, _ := strconv.ParseInt(byteRange[0], 10, 64)
				var end int64
				if byteRange[1] != "" {
					end, _ = strconv.ParseInt(byteRange[1], 10, 64)
				} else {
					end = file.FileSize - 1
				}

				if start < end && end < file.FileSize {
					// 定位到起始位置
					f.Seek(start, 0)
					c.Status(http.StatusPartialContent)
					c.Header("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, file.FileSize))
					c.Header("Content-Length", strconv.FormatInt(end-start+1, 10))
					io.CopyN(c.Writer, reader, end-start+1)
					return
				}
			}
		}
	}

	// 正常下载
	io.Copy(c.Writer, reader)
}

// ListFiles 列出用户文件
func (h *FileHandler) ListFiles(c *gin.Context) {
	userID, err := GetCurrentUserID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    401,
			"message": "未登录",
		})
		return
	}

	isAdmin := IsCurrentUserAdmin(c)

	// 分页参数
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize

	files, total, err := h.storageService.ListFiles(userID, isAdmin, offset, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "获取文件列表失败: " + err.Error(),
		})
		return
	}

	// 格式化文件信息
	fileList := make([]gin.H, 0, len(files))
	for _, file := range files {
		fileList = append(fileList, gin.H{
			"file_uuid":        file.FileUUID,
			"original_name":    file.OriginalName,
			"file_size":        file.FileSize,
			"file_size_formatted": utils.FormatFileSize(file.FileSize),
			"mime_type":        file.MimeType,
			"status":           file.Status,
			"total_chunks":     file.TotalChunks,
			"uploaded_chunks":  file.UploadedChunks,
			"is_public":        file.IsPublic,
			"expire_at":        file.ExpireAt,
			"download_count":   file.DownloadCount,
			"reference_count":  file.ReferenceCount,
			"created_at":       file.CreatedAt,
			"last_accessed_at": file.LastAccessedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"list":      fileList,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
	})
}

// DeleteFile 删除文件
func (h *FileHandler) DeleteFile(c *gin.Context) {
	fileUUID := c.Param("file_uuid")
	if fileUUID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少文件UUID",
		})
		return
	}

	userID, err := GetCurrentUserID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    401,
			"message": "未登录",
		})
		return
	}

	isAdmin := IsCurrentUserAdmin(c)

	if err := h.storageService.DeleteFile(fileUUID, userID, isAdmin); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "删除文件失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "文件删除成功",
	})
}

// SetFilePublic 设置文件公开/私有
func (h *FileHandler) SetFilePublic(c *gin.Context) {
	fileUUID := c.Param("file_uuid")
	if fileUUID == "" {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "缺少文件UUID",
		})
		return
	}

	userID, err := GetCurrentUserID(c)
	if err != nil {
		c.JSON(http.StatusUnauthorized, gin.H{
			"code":    401,
			"message": "未登录",
		})
		return
	}

	isAdmin := IsCurrentUserAdmin(c)

	var req struct {
		IsPublic bool `json:"is_public"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	if err := h.storageService.SetFilePublic(fileUUID, req.IsPublic, userID, isAdmin); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "操作失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "操作成功",
	})
}

// AdminHandler 管理员相关处理器
type AdminHandler struct {
	authService     *service.AuthService
	storageService  *service.StorageService
	lifecycleService *service.LifecycleService
}

// NewAdminHandler 创建管理员处理器
func NewAdminHandler(authSvc *service.AuthService, storageSvc *service.StorageService, lifecycleSvc *service.LifecycleService) *AdminHandler {
	return &AdminHandler{
		authService:     authSvc,
		storageService:  storageSvc,
		lifecycleService: lifecycleSvc,
	}
}

// ListUsers 列出所有用户
func (h *AdminHandler) ListUsers(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	offset := (page - 1) * pageSize

	users, total, err := h.authService.ListUsers(offset, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "获取用户列表失败: " + err.Error(),
		})
		return
	}

	userList := make([]gin.H, 0, len(users))
	for _, user := range users {
		userList = append(userList, gin.H{
			"id":            user.ID,
			"username":      user.Username,
			"email":         user.Email,
			"role":          user.Role,
			"is_active":     user.IsActive,
			"last_login_at": user.LastLoginAt,
			"created_at":    user.CreatedAt,
		})
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"list":      userList,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
	})
}

// UpdateUserStatus 更新用户状态
func (h *AdminHandler) UpdateUserStatus(c *gin.Context) {
	userIDStr := c.Param("user_id")
	userID, err := strconv.ParseUint(userIDStr, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "无效的用户ID",
		})
		return
	}

	var req struct {
		IsActive bool `json:"is_active"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	if err := h.authService.UpdateUserStatus(uint(userID), req.IsActive); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "操作失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "操作成功",
	})
}

// UpdateUserRole 更新用户角色
func (h *AdminHandler) UpdateUserRole(c *gin.Context) {
	userIDStr := c.Param("user_id")
	userID, err := strconv.ParseUint(userIDStr, 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "无效的用户ID",
		})
		return
	}

	var req struct {
		Role string `json:"role" binding:"required"`
	}

	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{
			"code":    400,
			"message": "请求参数错误: " + err.Error(),
		})
		return
	}

	if err := h.authService.UpdateUserRole(uint(userID), model.UserRole(req.Role)); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"code":    500,
			"message": "操作失败: " + err.Error(),
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "操作成功",
	})
}

// TriggerCleanup 手动触发清理任务
func (h *AdminHandler) TriggerCleanup(c *gin.Context) {
	go h.lifecycleService.Cleanup()

	c.JSON(http.StatusOK, gin.H{
		"code":    200,
		"message": "清理任务已启动",
	})
}

// GetSystemStats 获取系统统计
func (h *AdminHandler) GetSystemStats(c *gin.Context) {
	var totalFiles, totalUsers int64
	var totalStorage int64

	h.authService.db.Model(&model.User{}).Count(&totalUsers)
	h.authService.db.Model(&model.File{}).Count(&totalFiles)

	// 计算总存储量
	var files []model.File
	h.authService.db.Model(&model.File{}).Where("status = ?", model.StatusCompleted).Find(&files)
	for _, f := range files {
		totalStorage += f.FileSize
	}

	c.JSON(http.StatusOK, gin.H{
		"code": 200,
		"data": gin.H{
			"total_users":        totalUsers,
			"total_files":        totalFiles,
			"total_storage":      totalStorage,
			"total_storage_formatted": utils.FormatFileSize(totalStorage),
			"timestamp":          time.Now(),
		},
	})
}
