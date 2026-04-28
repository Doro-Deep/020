package service

import (
	"distributed-file-storage/internal/config"
	"distributed-file-storage/internal/model"
	"distributed-file-storage/pkg/utils"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"gorm.io/gorm"
)

// AuthService 认证服务
// 负责用户认证、JWT Token管理、权限验证
type AuthService struct {
	db     *gorm.DB
	config *config.AuthConfig
}

// NewAuthService 创建认证服务实例
func NewAuthService(db *gorm.DB, cfg *config.AuthConfig) *AuthService {
	return &AuthService{
		db:     db,
		config: cfg,
	}
}

// Claims JWT声明结构
type Claims struct {
	UserID   uint           `json:"user_id"`
	Username string         `json:"username"`
	Role     model.UserRole `json:"role"`
	jwt.RegisteredClaims
}

// Login 用户登录
func (s *AuthService) Login(username, password string) (string, *model.User, error) {
	var user model.User
	if err := s.db.Where("username = ?", username).First(&user).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return "", nil, errors.New("invalid username or password")
		}
		return "", nil, err
	}

	// 验证密码
	if !model.VerifyPassword(user.PasswordHash, password) {
		return "", nil, errors.New("invalid username or password")
	}

	// 检查用户是否激活
	if !user.IsActive {
		return "", nil, errors.New("user account is disabled")
	}

	// 更新最后登录时间
	now := time.Now()
	s.db.Model(&user).Update("last_login_at", &now)

	// 生成JWT Token
	token, err := s.generateToken(&user)
	if err != nil {
		return "", nil, fmt.Errorf("failed to generate token: %w", err)
	}

	return token, &user, nil
}

// Register 用户注册
func (s *AuthService) Register(username, password, email string) (*model.User, error) {
	// 检查用户名是否已存在
	var existingUser model.User
	if err := s.db.Where("username = ?", username).First(&existingUser).Error; err == nil {
		return nil, errors.New("username already exists")
	} else if err != gorm.ErrRecordNotFound {
		return nil, err
	}

	// 加密密码
	hashedPassword, err := model.HashPassword(password)
	if err != nil {
		return nil, err
	}

	// 创建用户
	user := &model.User{
		Username:     username,
		PasswordHash: hashedPassword,
		Email:        email,
		Role:         model.RoleUser,
		IsActive:     true,
	}

	if err := s.db.Create(user).Error; err != nil {
		return nil, fmt.Errorf("failed to create user: %w", err)
	}

	return user, nil
}

// ValidateToken 验证JWT Token
func (s *AuthService) ValidateToken(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		// 验证签名算法
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}
		return []byte(s.config.JWTSecret), nil
	})

	if err != nil {
		return nil, err
	}

	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return claims, nil
	}

	return nil, errors.New("invalid token")
}

// generateToken 生成JWT Token
func (s *AuthService) generateToken(user *model.User) (string, error) {
	expireTime := time.Now().Add(s.config.TokenExpire)

	claims := &Claims{
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expireTime),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			NotBefore: jwt.NewNumericDate(time.Now()),
			Issuer:    "distributed-file-storage",
			Subject:   fmt.Sprintf("%d", user.ID),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.config.JWTSecret))
}

// GetUserByID 根据ID获取用户
func (s *AuthService) GetUserByID(userID uint) (*model.User, error) {
	var user model.User
	if err := s.db.First(&user, userID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, errors.New("user not found")
		}
		return nil, err
	}
	return &user, nil
}

// HasPermission 检查用户是否有指定权限
func (s *AuthService) HasPermission(user *model.User, permission string) bool {
	if user == nil {
		return false
	}
	return user.HasPermission(permission)
}

// IsAdmin 检查用户是否是管理员
func (s *AuthService) IsAdmin(user *model.User) bool {
	return user != nil && user.Role == model.RoleAdmin
}

// CanAccessFile 检查用户是否可以访问指定文件
func (s *AuthService) CanAccessFile(user *model.User, file *model.File) bool {
	return file.CanAccess(user)
}

// CanModifyFile 检查用户是否可以修改指定文件
func (s *AuthService) CanModifyFile(user *model.User, file *model.File) bool {
	if s.IsAdmin(user) {
		return true
	}
	if user == nil {
		return false
	}
	return file.OwnerID == user.ID
}

// ChangePassword 修改密码
func (s *AuthService) ChangePassword(userID uint, oldPassword, newPassword string) error {
	user, err := s.GetUserByID(userID)
	if err != nil {
		return err
	}

	// 验证旧密码
	if !model.VerifyPassword(user.PasswordHash, oldPassword) {
		return errors.New("invalid old password")
	}

	// 加密新密码
	newHashedPassword, err := model.HashPassword(newPassword)
	if err != nil {
		return err
	}

	// 更新密码
	return s.db.Model(user).Update("password_hash", newHashedPassword).Error
}

// ListUsers 列出所有用户（管理员权限）
func (s *AuthService) ListUsers(offset, limit int) ([]model.User, int64, error) {
	var users []model.User
	var total int64

	// 统计总数
	if err := s.db.Model(&model.User{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 查询数据
	if err := s.db.Order("created_at DESC").
		Offset(offset).Limit(limit).
		Find(&users).Error; err != nil {
		return nil, 0, err
	}

	return users, total, nil
}

// UpdateUserStatus 更新用户状态（管理员权限）
func (s *AuthService) UpdateUserStatus(userID uint, isActive bool) error {
	return s.db.Model(&model.User{}).Where("id = ?", userID).Update("is_active", isActive).Error
}

// UpdateUserRole 更新用户角色（管理员权限）
func (s *AuthService) UpdateUserRole(userID uint, role model.UserRole) error {
	// 验证角色有效性
	switch role {
	case model.RoleAdmin, model.RoleUser, model.RoleGuest:
	default:
		return errors.New("invalid role")
	}

	return s.db.Model(&model.User{}).Where("id = ?", userID).Update("role", role).Error
}

// GenerateTempToken 生成临时访问令牌
// 用于文件分享等场景
func (s *AuthService) GenerateTempToken(fileUUID string, expireHours int) (string, error) {
	if expireHours <= 0 {
		expireHours = 24 // 默认24小时
	}

	// 生成随机令牌
	token := utils.GenerateUUID()

	// 这里可以保存到数据库或缓存
	// 简化实现：直接返回UUID作为临时令牌

	return token, nil
}
