package middleware

import (
	"fiber-app/config"
	"fiber-app/database"
	"fiber-app/models"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"gorm.io/gorm"
)

type AuthMiddlewareStruct struct{ DB *gorm.DB }

var authRateLimits = struct {
	sync.Mutex
	clients map[string]rateLimitEntry
}{clients: make(map[string]rateLimitEntry)}

type rateLimitEntry struct {
	started time.Time
	count   int
}

func RateLimit(max int, window time.Duration) fiber.Handler {
	return func(ctx *fiber.Ctx) error {
		now := time.Now()
		key := ctx.IP() + ":" + ctx.Path()
		authRateLimits.Lock()
		entry := authRateLimits.clients[key]
		if now.Sub(entry.started) >= window {
			entry = rateLimitEntry{started: now}
		}
		entry.count++
		authRateLimits.clients[key] = entry
		blocked := entry.count > max
		if len(authRateLimits.clients) > 10000 {
			for client, value := range authRateLimits.clients {
				if now.Sub(value.started) >= window {
					delete(authRateLimits.clients, client)
				}
			}
		}
		authRateLimits.Unlock()
		if blocked {
			return ctx.Status(fiber.StatusTooManyRequests).JSON(fiber.Map{"message": "Too many attempts. Please wait and try again."})
		}
		return ctx.Next()
	}
}

func AuthMiddleware(ctx *fiber.Ctx) error {
	header := strings.Fields(ctx.Get(fiber.HeaderAuthorization))
	if len(header) != 2 || !strings.EqualFold(header[0], "Bearer") || header[1] == "" {
		return unauthorized(ctx)
	}

	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer("fiber-wms"), jwt.WithAudience("wms-app"))
	token, err := parser.Parse(header[1], func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fiber.ErrUnauthorized
		}
		return []byte(config.JWTSecret), nil
	})
	if err != nil || token == nil || !token.Valid {
		return unauthorized(ctx)
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok || claims["token_type"] != "access" {
		return unauthorized(ctx)
	}
	userID, ok := claims["user_id"].(float64)
	if !ok || userID <= 0 {
		return unauthorized(ctx)
	}
	sessionID, ok := claims["session_id"].(string)
	if !ok || sessionID == "" {
		return unauthorized(ctx)
	}

	db, err := database.GetDBConnection(config.DBUnit)
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Authentication service unavailable"})
	}
	now := time.Now()
	var session models.UserSession
	if err := db.Where("session_id = ? AND user_id = ? AND is_active = ? AND expires_at > ?", sessionID, uint64(userID), true, now).First(&session).Error; err != nil {
		return unauthorized(ctx)
	}
	if err := db.Model(&models.UserSession{}).Where("id = ?", session.ID).UpdateColumn("last_activity_at", now).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Authentication service unavailable"})
	}

	ctx.Locals("userID", userID)
	ctx.Locals("sessionID", sessionID)
	ctx.Locals("unit", config.DBUnit)
	ctx.Locals("userData", claims)
	return ctx.Next()
}

func unauthorized(ctx *fiber.Ctx) error {
	return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
}

func (a *AuthMiddlewareStruct) CheckPermission(requiredPermission string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		userID, ok := c.Locals("userID").(float64)
		if !ok {
			return unauthorized(c)
		}
		var user models.User
		if err := a.DB.Preload("Roles.Permissions").First(&user, uint(userID)).Error; err != nil {
			return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"message": "Forbidden: User not found"})
		}
		for _, role := range user.Roles {
			for _, permission := range role.Permissions {
				if permission.Name == requiredPermission {
					return c.Next()
				}
			}
		}
		return c.Status(fiber.StatusForbidden).JSON(fiber.Map{"message": "Forbidden: You do not have permission"})
	}
}

func LoginMiddleware(ctx *fiber.Ctx) error { return ctx.Next() }

func RequireAllowedOrigin(ctx *fiber.Ctx) error {
	if !config.IsAllowedOrigin(ctx.Get("Origin")) {
		return ctx.Status(fiber.StatusForbidden).JSON(fiber.Map{"message": "Request origin is not allowed"})
	}
	return ctx.Next()
}
