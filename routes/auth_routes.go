package routes

import (
	"fiber-app/config"
	"fiber-app/controllers"
	"fiber-app/database"
	"fiber-app/middleware"
	"time"

	"github.com/gofiber/fiber/v2"
)

func SetupAuthRoutes(app *fiber.App) {

	authController := &controllers.AuthController{}
	api := app.Group(config.MAIN_ROUTES + "/auth")
	api.Post("/login", middleware.RequireAllowedOrigin, middleware.RateLimit(5, time.Minute), controllers.Login)
	api.Post("/login/confirm", middleware.RequireAllowedOrigin, middleware.RateLimit(10, 5*time.Minute), controllers.LoginConfirm)
	api.Post("/login/sessions", middleware.RequireAllowedOrigin, middleware.RateLimit(10, 5*time.Minute), controllers.GetSessionActive)
	api.Post("/refresh", middleware.RequireAllowedOrigin, controllers.RefreshToken)
	api.Post("/logout", middleware.RequireAllowedOrigin, authController.Logout)

	api.Get("/is-logged-in", middleware.AuthMiddleware, database.InjectDBMiddleware(authController), authController.IsLoggedIn)

	forgotPasswordConfigController := &controllers.ForgotPasswordConfigController{}
	configAPI := app.Group(config.MAIN_ROUTES+"/auth/forgot-password-config", middleware.AuthMiddleware)
	configAPI.Use(database.InjectDBMiddleware(forgotPasswordConfigController))
	configAPI.Get("/", forgotPasswordConfigController.Get)
	configAPI.Put("/", forgotPasswordConfigController.Save)

	passwordResetController := &controllers.PasswordResetController{}
	publicResetAPI := app.Group(config.MAIN_ROUTES+"/auth/password", middleware.RequireAllowedOrigin)
	publicResetAPI.Use(database.InjectDBMiddleware(passwordResetController))
	publicResetAPI.Post("/forgot", middleware.RateLimit(5, 15*time.Minute), passwordResetController.Request)
	publicResetAPI.Post("/reset", middleware.RateLimit(10, 15*time.Minute), passwordResetController.Reset)
}
