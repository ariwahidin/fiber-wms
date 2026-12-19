package controllers

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fiber-app/config"
	"fiber-app/database"
	"fiber-app/models"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// ============================================================
// Controller
// ============================================================

type AuthController struct {
	DB *gorm.DB
}

func NewAuthController(DB *gorm.DB) *AuthController {
	return &AuthController{DB: DB}
}

// ============================================================
// Handlers
// ============================================================

func (c *AuthController) IsLoggedIn(ctx *fiber.Ctx) error {
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "User is logged in",
	})
}

func (c *AuthController) Logout(ctx *fiber.Ctx) error {
	now := time.Now()
	if raw := ctx.Cookies("refresh_token"); raw != "" {
		claims := jwt.MapClaims{}
		parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer("fiber-wms"), jwt.WithAudience("wms-app"))
		if token, err := parser.ParseWithClaims(raw, claims, func(token *jwt.Token) (interface{}, error) {
			if token.Method != jwt.SigningMethodHS256 {
				return nil, fiber.ErrUnauthorized
			}
			return []byte(config.JWTSecret), nil
		}); err == nil && token.Valid && claims["token_type"] == "refresh" {
			if sessionID, ok := claims["session_id"].(string); ok && sessionID != "" {
				var session models.UserSession
				if db, dbErr := database.GetDBConnection(config.DBUnit); dbErr == nil && db.Where("session_id = ? AND is_active = ? AND refresh_token_hash = ?", sessionID, true, hashRefreshToken(raw)).First(&session).Error == nil {
					db.Model(&session).Updates(map[string]interface{}{"is_active": false, "last_activity_at": now})
					db.Model(&models.LoginLog{}).Where("session_id = ? AND logout_at IS NULL", sessionID).Update("logout_at", now)
				}
			}
		}
	}
	ctx.Cookie(config.ClearTokenCookie())

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Logout successful",
	})
}

func Login(ctx *fiber.Ctx) error {
	var input struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}

	if err := ctx.BodyParser(&input); err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "Invalid request"})
	}
	if input.Email == "" || input.Password == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{"message": "Missing required fields"})
	}

	input.Email = strings.TrimSpace(input.Email)

	db, err := database.GetDBConnection(config.DBUnit)

	if err != nil {
		return errInternalDB(ctx)
	}

	ip, ua, browser, os, device := getClientInfo(ctx)
	now := time.Now()
	sessionID := uuid.New().String()

	// Default log entry (FAILED) — updated to SUCCESS inside LoginSuccess
	failLog := models.LoginLog{
		SessionID:   sessionID,
		Username:    input.Email,
		LoginAt:     &now,
		IPAddress:   ip,
		UserAgent:   ua,
		Browser:     browser,
		OS:          os,
		DeviceType:  device,
		LoginStatus: "FAILED",
		CreatedAt:   now,
	}

	var mUser models.User
	if err := db.Where("email = ? OR username = ?", input.Email, input.Email).First(&mUser).Error; err != nil {
		reason := "USER_NOT_FOUND"
		failLog.FailureReason = &reason
		db.Create(&failLog)

		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Invalid username or password"})
		}
		return errInternalDB(ctx)
	}

	if err := bcrypt.CompareHashAndPassword([]byte(mUser.Password), []byte(input.Password)); err != nil {
		reason := "WRONG_PASSWORD"
		uid := uint64(mUser.ID)
		failLog.UserID = &uid
		failLog.FailureReason = &reason
		db.Create(&failLog)
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Invalid username or password"})
	}

	// Check concurrent session conflict
	var active models.UserSession
	activeErr := db.Where("user_id = ? AND is_active = ? AND expires_at > ?", mUser.ID, true, now).First(&active).Error
	if activeErr == nil {
		conflict := models.LoginConflict{
			ID:        uuid.NewString(),
			UserID:    uint64(mUser.ID),
			ExpiresAt: now.Add(5 * time.Minute),
		}
		db.Create(&conflict)

		return ctx.Status(fiber.StatusConflict).JSON(fiber.Map{
			"success": false,
			"device":  device,
			"ip":      ip,
			"ua":      ua,
			"cid":     conflict.ID,
			"message": fmt.Sprintf("User already logged in on another device: %s, last activity at: %s",
				active.DeviceID, active.LastActivityAt.Format("2006-01-02 15:04:05")),
			"error": fmt.Sprintf("User already logged in on another device: %s, last activity at: %s",
				active.DeviceID, active.LastActivityAt.Format("2006-01-02 15:04:05")),
		})
	} else if !errors.Is(activeErr, gorm.ErrRecordNotFound) {
		return errInternalDB(ctx)
	}

	// New session
	if err := db.Create(&models.UserSession{
		UserID:         uint64(mUser.ID),
		SessionID:      sessionID,
		DeviceID:       device,
		IPAddress:      ip,
		UserAgent:      ua,
		IsActive:       true,
		LastActivityAt: now,
		ExpiresAt:      now.Add(24 * time.Hour),
	}).Error; err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed to create login session"})
	}

	return LoginSuccess(sessionID, mUser, ctx)
}

func LoginConfirm(ctx *fiber.Ctx) error {
	var req struct {
		ConflictID string `json:"conflict_id"`
	}
	if err := ctx.BodyParser(&req); err != nil || req.ConflictID == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "conflict_id required",
		})
	}

	db, err := database.GetDBConnection(config.DBUnit)
	if err != nil {
		return errInternalDB(ctx)
	}

	var conflict models.LoginConflict
	if err := db.Where("id = ? AND expires_at > ?", req.ConflictID, time.Now()).First(&conflict).Error; err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "conflict_id not found",
		})
	}

	var mUser models.User
	if err := db.Where("id = ?", conflict.UserID).First(&mUser).Error; err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "user not found",
		})
	}

	ip, ua, _, _, device := getClientInfo(ctx)
	now := time.Now()
	sessionID := uuid.New().String()
	err = db.Transaction(func(tx *gorm.DB) error {
		claimed := tx.Model(&models.LoginConflict{}).Where("id = ? AND user_id = ? AND expires_at > ?", req.ConflictID, conflict.UserID, now).Update("expires_at", now)
		if claimed.Error != nil {
			return claimed.Error
		}
		if claimed.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		if err := tx.Model(&models.UserSession{}).Where("user_id = ? AND is_active = ?", mUser.ID, true).Updates(map[string]interface{}{"is_active": false, "last_activity_at": now}).Error; err != nil {
			return err
		}
		return tx.Create(&models.UserSession{UserID: uint64(mUser.ID), SessionID: sessionID, IPAddress: ip, UserAgent: ua, IsActive: true, DeviceID: device, LastActivityAt: now, ExpiresAt: now.Add(24 * time.Hour)}).Error
	})
	if err != nil {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"success": false, "message": "Login challenge is invalid or expired"})
	}

	return LoginSuccess(sessionID, mUser, ctx)
}

func GetSessionActive(ctx *fiber.Ctx) error {
	var req struct {
		ConflictID string `json:"conflict_id"`
	}
	if err := ctx.BodyParser(&req); err != nil || req.ConflictID == "" {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "conflict_id required",
		})
	}

	db, err := database.GetDBConnection(config.DBUnit)
	if err != nil {
		return errInternalDB(ctx)
	}

	var conflict models.LoginConflict
	if err := db.Where("id = ? AND expires_at > ?", req.ConflictID, time.Now()).First(&conflict).Error; err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "conflict_id not found",
		})
	}

	var sessions []models.UserSession
	if err := db.Where("user_id = ? AND is_active = ? AND expires_at > ?", conflict.UserID, true, time.Now()).Find(&sessions).Error; err != nil {
		return ctx.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"success": false,
			"message": "failed to fetch sessions",
		})
	}

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Session active",
		"data":    sessions,
	})
}

func RefreshToken(ctx *fiber.Ctx) error {
	raw := ctx.Cookies("refresh_token")
	if raw == "" {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
	}
	claims := jwt.MapClaims{}
	parser := jwt.NewParser(jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithIssuer("fiber-wms"), jwt.WithAudience("wms-app"))
	token, err := parser.ParseWithClaims(raw, claims, func(token *jwt.Token) (interface{}, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, fiber.ErrUnauthorized
		}
		return []byte(config.JWTSecret), nil
	})
	if err != nil || token == nil || !token.Valid || claims["token_type"] != "refresh" {
		ctx.Cookie(config.ClearTokenCookie())
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
	}
	userID, ok := claims["user_id"].(float64)
	sessionID, sessionOK := claims["session_id"].(string)
	if !ok || userID <= 0 || !sessionOK || sessionID == "" {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
	}

	db, err := database.GetDBConnection(config.DBUnit)
	if err != nil {
		return errInternalDB(ctx)
	}
	now := time.Now()
	var session models.UserSession
	if err := db.Where("user_id = ? AND session_id = ? AND is_active = ? AND expires_at > ?", uint64(userID), sessionID, true, now).First(&session).Error; err != nil {
		ctx.Cookie(config.ClearTokenCookie())
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
	}
	oldHash := hashRefreshToken(raw)
	if session.RefreshTokenHash != "" && session.RefreshTokenHash != oldHash {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Refresh token has already been rotated"})
	}

	var user models.User
	if err := db.Preload("Roles").First(&user, uint(userID)).Error; err != nil {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Unauthorized"})
	}
	permissionIDs, err := fetchPermissionIDs(db, user.ID)
	if err != nil {
		return errInternalDB(ctx)
	}
	menus, err := fetchMenus(db, permissionIDs)
	if err != nil {
		return errInternalDB(ctx)
	}
	permissions, err := fetchPermissionStrings(db, user.ID)
	if err != nil {
		return errInternalDB(ctx)
	}
	roles := make([]string, 0, len(user.Roles))
	for _, role := range user.Roles {
		roles = append(roles, role.Name)
	}
	accessToken, nextRefreshToken, err := generateTokenPair(user.ID, sessionID, permissions, roles)
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed to generate token"})
	}
	claim := db.Model(&models.UserSession{}).Where("id = ? AND is_active = ? AND expires_at > ? AND refresh_token_hash = ?", session.ID, true, now, session.RefreshTokenHash).
		Update("refresh_token_hash", hashRefreshToken(nextRefreshToken))
	if claim.Error != nil {
		return errInternalDB(ctx)
	}
	if claim.RowsAffected != 1 {
		return ctx.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"message": "Refresh token has already been rotated"})
	}
	ctx.Cookie(config.GetTokenCookie(nextRefreshToken))
	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true, "message": "Token refreshed successfully", "x_token": accessToken,
		"user":        fiber.Map{"id": user.ID, "email": user.Email, "username": user.Username, "name": user.Name, "base_url": user.BaseRoute, "unit": config.DBUnit, "roles": user.Roles},
		"permissions": permissions, "menus": buildMenuResponse(menus),
	})
}

// ============================================================
// LoginSuccess
// ============================================================

func LoginSuccess(sessionID string, mUser models.User, ctx *fiber.Ctx) error {
	db, err := database.GetDBConnection(config.DBUnit)
	if err != nil {
		return errInternalDB(ctx)
	}

	if err := createLoginLog(db, sessionID, mUser, ctx); err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Failed to record login log",
		})
	}

	// Fetch permissionIDs dulu — dibutuhkan oleh fetchMenus
	permissionIDs, err := fetchPermissionIDs(db, mUser.ID)
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Failed to get permissions",
		})
	}

	// Fetch menus, permission strings, dan roles secara concurrent
	type menuResult struct {
		menus []models.Menu
		err   error
	}
	type roleResult struct {
		user models.User
		err  error
	}
	type permStringResult struct {
		perms []string
		err   error
	}

	menuCh := make(chan menuResult, 1)
	roleCh := make(chan roleResult, 1)
	permStrCh := make(chan permStringResult, 1)

	go func() {
		menus, err := fetchMenus(db, permissionIDs)
		menuCh <- menuResult{menus, err}
	}()

	go func() {
		var u models.User
		err := db.Preload("Roles").First(&u, mUser.ID).Error
		roleCh <- roleResult{u, err}
	}()

	go func() {
		perms, err := fetchPermissionStrings(db, mUser.ID)
		permStrCh <- permStringResult{perms, err}
	}()

	mr := <-menuCh
	if mr.err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Failed to get menus",
		})
	}

	rr := <-roleCh
	if rr.err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Failed to get user roles",
		})
	}

	pr := <-permStrCh
	if pr.err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"message": "Failed to get permission strings",
		})
	}

	// Build role names untuk superadmin bypass di middleware
	roleNames := make([]string, 0, len(rr.user.Roles))
	for _, r := range rr.user.Roles {
		roleNames = append(roleNames, r.Name)
	}

	accessToken, refreshToken, err := generateTokenPair(mUser.ID, sessionID, pr.perms, roleNames)
	if err != nil {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed to generate authentication tokens"})
	}
	result := db.Model(&models.UserSession{}).Where("user_id = ? AND session_id = ? AND is_active = ?", mUser.ID, sessionID, true).
		Update("refresh_token_hash", hashRefreshToken(refreshToken))
	if result.Error != nil || result.RowsAffected != 1 {
		return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"message": "Failed to secure login session"})
	}
	ctx.Cookie(config.GetTokenCookie(refreshToken))

	return ctx.Status(fiber.StatusOK).JSON(fiber.Map{
		"success": true,
		"message": "Login successfully",
		"x_token": accessToken,
		"user": fiber.Map{
			"id":       mUser.ID,
			"email":    mUser.Email,
			"username": mUser.Username,
			"name":     mUser.Name,
			"base_url": mUser.BaseRoute,
			"unit":     config.DBUnit,
			"roles":    rr.user.Roles,
		},
		"permissions": pr.perms, // ["supplier:read", "inbound:create", ...]
		"menus":       buildMenuResponse(mr.menus),
	})
}

// ============================================================
// Private helpers
// ============================================================

// fetchPermissionIDs mengambil ID permission user — dipakai untuk filter menu
func fetchPermissionIDs(db *gorm.DB, userID uint) ([]uint, error) {
	var ids []uint
	err := db.Table("permissions").
		Select("permissions.id").
		Joins("JOIN role_permissions rp ON rp.permission_id = permissions.id").
		Joins("JOIN user_roles ur ON ur.role_id = rp.role_id").
		Where("ur.user_id = ?", userID).
		Group("permissions.id").
		Pluck("permissions.id", &ids).Error
	return ids, err
}

// fetchPermissionStrings mengambil permission dalam format "resource:action"
// dipakai untuk inject ke JWT claims dan dikirim ke frontend
func fetchPermissionStrings(db *gorm.DB, userID uint) ([]string, error) {
	type row struct {
		Resource string
		Action   string
	}
	var rows []row
	err := db.Table("permissions").
		Select("permissions.resource, permissions.action").
		Joins("JOIN role_permissions rp ON rp.permission_id = permissions.id").
		Joins("JOIN user_roles ur ON ur.role_id = rp.role_id").
		Where("ur.user_id = ? AND permissions.resource != '' AND permissions.action != ''", userID).
		Group("permissions.resource, permissions.action").
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}

	perms := make([]string, 0, len(rows))
	for _, r := range rows {
		perms = append(perms, r.Resource+":"+r.Action)
	}
	return perms, nil
}

// fetchMenus mengambil menu parent + children berdasarkan permissionIDs
func fetchMenus(db *gorm.DB, permissionIDs []uint) ([]models.Menu, error) {
	var menus []models.Menu
	err := db.Model(&models.Menu{}).
		Joins("JOIN menu_permissions mp ON mp.menu_id = menus.id").
		Where("mp.permission_id IN ?", permissionIDs).
		Where("menus.parent_id IS NULL").
		Preload("Children", func(tx *gorm.DB) *gorm.DB {
			return tx.
				Joins("JOIN menu_permissions mp2 ON mp2.menu_id = menus.id").
				Where("mp2.permission_id IN ?", permissionIDs).
				Order("menu_order asc")
		}).
		Order("menu_order asc").
		Find(&menus).Error
	return menus, err
}

func createLoginLog(db *gorm.DB, sessionID string, mUser models.User, ctx *fiber.Ctx) error {
	ip, ua, browser, os, device := getClientInfo(ctx)
	now := time.Now()
	uid := uint64(mUser.ID)

	return db.Create(&models.LoginLog{
		UserID:        &uid,
		Username:      mUser.Username,
		IPAddress:     ip,
		UserAgent:     ua,
		LoginAt:       &now,
		OS:            os,
		DeviceType:    device,
		Browser:       browser,
		LoginStatus:   "SUCCESS",
		SessionID:     sessionID,
		FailureReason: nil,
	}).Error
}

// generateTokenPair membuat access token (berisi permissions & roles) dan refresh token
func generateTokenPair(userID interface{}, sessionID string, permissions []string, roles []string) (accessToken, refreshToken string, err error) {
	now := time.Now()
	secret := []byte(config.JWTSecret)

	access := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id":     userID,
		"session_id":  sessionID,
		"permissions": permissions,
		"roles":       roles,
		"token_type":  "access",
		"iss":         "fiber-wms",
		"aud":         "wms-app",
		"iat":         now.Unix(),
		"exp":         now.Add(15 * time.Minute).Unix(),
		"jti":         uuid.NewString(),
	})

	refresh := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"user_id":    userID,
		"session_id": sessionID,
		"token_type": "refresh",
		"iss":        "fiber-wms",
		"aud":        "wms-app",
		"iat":        now.Unix(),
		"exp":        now.Add(24 * time.Hour).Unix(),
		"jti":        uuid.NewString(),
	})

	if accessToken, err = access.SignedString(secret); err != nil {
		return "", "", fmt.Errorf("failed to generate access token")
	}
	if refreshToken, err = refresh.SignedString(secret); err != nil {
		return "", "", fmt.Errorf("failed to generate refresh token")
	}
	return
}

func hashRefreshToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func buildMenuResponse(menus []models.Menu) []map[string]interface{} {
	result := make([]map[string]interface{}, 0, len(menus))
	for _, menu := range menus {
		sort.Slice(menu.Children, func(i, j int) bool {
			return menu.Children[i].MenuOrder < menu.Children[j].MenuOrder
		})

		children := make([]map[string]interface{}, 0, len(menu.Children))
		for _, child := range menu.Children {
			children = append(children, map[string]interface{}{
				"title": child.Name,
				"url":   child.Path,
			})
		}

		result = append(result, map[string]interface{}{
			"title":    menu.Name,
			"url":      menu.Path,
			"icon":     menu.Icon,
			"isActive": true,
			"items":    children,
		})
	}
	return result
}

func getClientInfo(ctx *fiber.Ctx) (ip, ua, browser, os, device string) {
	ip = ctx.IP()
	ua = ctx.Get("User-Agent")
	uaLower := strings.ToLower(ua)

	switch {
	case strings.Contains(uaLower, "chrome"):
		browser = "Chrome"
	case strings.Contains(uaLower, "firefox"):
		browser = "Firefox"
	case strings.Contains(uaLower, "safari"):
		browser = "Safari"
	default:
		browser = "Unknown"
	}

	switch {
	case strings.Contains(uaLower, "windows"):
		os = "Windows"
	case strings.Contains(uaLower, "android"):
		os = "Android"
	case strings.Contains(uaLower, "iphone"):
		os = "iOS"
	case strings.Contains(uaLower, "linux"):
		os = "Linux"
	default:
		os = "Unknown"
	}

	if strings.Contains(uaLower, "mobile") {
		device = "MOBILE"
	} else {
		device = "DESKTOP"
	}
	return
}

// errInternalDB shorthand untuk response error koneksi DB
func errInternalDB(ctx *fiber.Ctx) error {
	return ctx.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
		"message": "Failed to connect to database",
	})
}
