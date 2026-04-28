package api

import (
	"distributed-file-storage/internal/model"
	"distributed-file-storage/internal/service"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// Middleware 中间件集合
type Middleware struct {
	authService *service.AuthService
}

// NewMiddleware 创建中间件实例
func NewMiddleware(authSvc *service.AuthService) *Middleware {
	return &Middleware{
		authService: authSvc,
	}
}

// JWTAuth JWT认证中间件
// 从请求头中提取Bearer Token并验证
func (m *Middleware) JWTAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 从请求头获取Token
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "未提供认证令牌",
			})
			c.Abort()
			return
		}

		// 解析Bearer Token
		parts := strings.SplitN(authHeader, " ", 2)
		if !(len(parts) == 2 && parts[0] == "Bearer") {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "认证令牌格式错误",
			})
			c.Abort()
			return
		}

		// 验证Token
		claims, err := m.authService.ValidateToken(parts[1])
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "令牌无效或已过期",
			})
			c.Abort()
			return
		}

		// 获取用户信息
		user, err := m.authService.GetUserByID(claims.UserID)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "用户不存在",
			})
			c.Abort()
			return
		}

		// 检查用户是否激活
		if !user.IsActive {
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": "账户已被禁用",
			})
			c.Abort()
			return
		}

		// 将用户信息存入上下文
		c.Set("user", user)
		c.Set("userID", user.ID)
		c.Set("isAdmin", user.Role == model.RoleAdmin)

		c.Next()
	}
}

// OptionalAuth 可选认证中间件
// 如果提供了Token则验证，否则允许匿名访问
func (m *Middleware) OptionalAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if !(len(parts) == 2 && parts[0] == "Bearer") {
			c.Next()
			return
		}

		claims, err := m.authService.ValidateToken(parts[1])
		if err != nil {
			c.Next()
			return
		}

		user, err := m.authService.GetUserByID(claims.UserID)
		if err != nil {
			c.Next()
			return
		}

		if !user.IsActive {
			c.Next()
			return
		}

		c.Set("user", user)
		c.Set("userID", user.ID)
		c.Set("isAdmin", user.Role == model.RoleAdmin)

		c.Next()
	}
}

// RequireAdmin 要求管理员权限的中间件
func (m *Middleware) RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		isAdmin, exists := c.Get("isAdmin")
		if !exists || !isAdmin.(bool) {
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": "需要管理员权限",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// RequirePermission 要求特定权限的中间件
func (m *Middleware) RequirePermission(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userVal, exists := c.Get("user")
		if !exists {
			c.JSON(http.StatusUnauthorized, gin.H{
				"code":    401,
				"message": "需要登录",
			})
			c.Abort()
			return
		}

		user := userVal.(*model.User)
		if !m.authService.HasPermission(user, permission) {
			c.JSON(http.StatusForbidden, gin.H{
				"code":    403,
				"message": "权限不足",
			})
			c.Abort()
			return
		}
		c.Next()
	}
}

// GetCurrentUser 从上下文中获取当前用户
func GetCurrentUser(c *gin.Context) (*model.User, error) {
	userVal, exists := c.Get("user")
	if !exists {
		return nil, errors.New("user not found in context")
	}
	return userVal.(*model.User), nil
}

// GetCurrentUserID 从上下文中获取当前用户ID
func GetCurrentUserID(c *gin.Context) (uint, error) {
	userIDVal, exists := c.Get("userID")
	if !exists {
		return 0, errors.New("user ID not found in context")
	}
	return userIDVal.(uint), nil
}

// IsCurrentUserAdmin 检查当前用户是否是管理员
func IsCurrentUserAdmin(c *gin.Context) bool {
	isAdmin, exists := c.Get("isAdmin")
	return exists && isAdmin.(bool)
}
