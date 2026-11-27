package main

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"agentic-ai-backend/config"
	"agentic-ai-backend/handlers"
	"agentic-ai-backend/internal/httpguard"
	"agentic-ai-backend/middleware"
)

// registerRoutes puts every API route on the router, with the rate limits that guard it.
func registerRoutes(router *gin.Engine) {
	// Stricter limits where a request is expensive or can be abused. Keyed by
	// address before sign-in and by user after it. In memory: see
	// docs/phase7-public-readiness.md for running more than one instance.
	loginLimit := httpguard.RateLimit(httpguard.NewLimiter(10, 10), httpguard.ByIP)
	registerLimit := httpguard.RateLimit(httpguard.NewLimiter(3, 5), httpguard.ByIP)
	adminLoginLimit := httpguard.RateLimit(httpguard.NewLimiter(5, 5), httpguard.ByIP)
	refreshLimit := httpguard.RateLimit(httpguard.NewLimiter(60, 20), httpguard.ByIP)
	// Each e-mail code endpoint gets a bucket of its own (10 a minute). Before sign-in the
	// key is the address; after it, the user, so people behind one address do not share it.
	otpLimit := func(key func(*gin.Context) string) gin.HandlerFunc {
		return httpguard.RateLimit(httpguard.NewLimiter(10, 10), key)
	}
	userLimit := httpguard.RateLimit(httpguard.NewLimiter(300, 60), httpguard.ByUserOrIP)
	chatLimit := httpguard.RateLimit(httpguard.NewLimiter(30, 10), httpguard.ByUserOrIP)
	importLimit := httpguard.RateLimit(httpguard.NewLimiter(10, 5), httpguard.ByUserOrIP)
	executionLimit := httpguard.RateLimit(httpguard.NewLimiter(20, 10), httpguard.ByUserOrIP)

	// Uploaded feedback images are not served publicly: see the feedback attachment
	// routes below, which check who is asking.

	// ============================================================
	// API
	// ============================================================

	api := router.Group("/api")

	// Liveness: the process answers. Readiness: it can also reach its database, so a
	// load balancer stops sending traffic to an instance that cannot serve it.
	api.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	api.GET("/ready", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		sqlDB, err := config.DB.DB()
		if err == nil {
			err = sqlDB.PingContext(ctx)
		}
		if err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"ok": false})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	// ============================================================
	// PUBLIC SYSTEM ROUTES
	// ============================================================

	api.GET(
		"/system/maintenance",
		handlers.GetMaintenanceStatus,
	)

	// The gallery is public: a visitor who has not signed in may look around first
	// (WEBSITE-BUILDER.md, section 2, rule 5). It shows only published websites an
	// admin chose, never their owner or description.
	api.GET("/sites/showcase", httpguard.RateLimit(httpguard.NewLimiter(120, 30), httpguard.ByIP), handlers.GetSiteShowcase)

	// ============================================================
	// AUTH
	// ============================================================

	auth := api.Group("/auth")

	{
		auth.POST(
			"/register",
			registerLimit,
			handlers.Register,
		)

		auth.POST(
			"/login",
			loginLimit,
			handlers.Login,
		)

		auth.POST(
			"/google",
			loginLimit,
			handlers.GoogleLogin,
		)

		auth.POST(
			"/refresh",
			refreshLimit,
			handlers.Refresh,
		)

		auth.POST(
			"/logout",
			handlers.Logout,
		)

		// Sign-up confirmed by an e-mailed code. Nothing is created until verify.
		auth.POST("/register/request", registerLimit, handlers.RequestRegisterOTP)
		auth.POST("/register/resend", otpLimit(httpguard.ByIP), handlers.ResendRegisterOTP)
		auth.POST("/register/verify", otpLimit(httpguard.ByIP), handlers.VerifyRegisterOTP)

		auth.POST(
			"/forgot-password/request",
			otpLimit(httpguard.ByIP),
			handlers.RequestPasswordReset,
		)

		auth.POST(
			"/forgot-password/verify",
			otpLimit(httpguard.ByIP),
			handlers.VerifyPasswordResetOTP,
		)

		auth.POST(
			"/forgot-password/reset",
			otpLimit(httpguard.ByIP),
			handlers.ResetPasswordWithOTP,
		)

		// A message to the admins from an account waiting to be deleted; the token from
		// the refused sign-in proves who sends it.
		auth.POST("/deletion-appeal", otpLimit(httpguard.ByIP), handlers.SendDeletionAppeal)
	}

	// GitHub sends the browser back here; the one-time state says whose connection it is.
	api.GET("/integrations/github/callback", otpLimit(httpguard.ByIP), handlers.GitHubCallback)

	// ============================================================
	// PROTECTED ROUTES
	// ============================================================

	protected := api.Group("")

	protected.Use(
		middleware.AuthMiddleware(),
		userLimit,
	)

	// ============================================================
	// USER FEEDBACK
	// ============================================================
	protected.GET("/integrations/github", handlers.GetGitHubConnection)
	protected.POST("/integrations/github/connect", otpLimit(httpguard.ByUserOrIP), handlers.StartGitHubConnect)
	protected.DELETE("/integrations/github", otpLimit(httpguard.ByUserOrIP), handlers.DeleteGitHubConnection)
	protected.POST("/me/delete/request", otpLimit(httpguard.ByUserOrIP), handlers.RequestDeleteAccountOTP)
	protected.POST("/me/email/change/request", otpLimit(httpguard.ByUserOrIP), handlers.RequestChangeEmailOTP)
	protected.POST("/me/email/change/resend", otpLimit(httpguard.ByUserOrIP), handlers.ResendChangeEmailOTP)
	protected.POST("/me/email/change/verify", otpLimit(httpguard.ByUserOrIP), handlers.VerifyChangeEmailOTP)

	protected.GET("/feedback", handlers.GetMyFeedback)
	protected.POST("/feedback", handlers.CreateFeedback)
	protected.PATCH("/feedback/:id/rating", handlers.RateMyFeedback)
	protected.DELETE("/feedback/:id", handlers.DeleteMyFeedback)
	protected.GET("/feedback/:id/attachment", handlers.GetMyFeedbackAttachment)

	{
		// ========================================================
		// CURRENT USER
		// ========================================================

		protected.GET(
			"/me",
			handlers.Me,
		)

		protected.PUT(
			"/me",
			handlers.UpdateMe,
		)

		protected.PUT(
			"/me/password",
			handlers.ChangePassword,
		)
		protected.GET("/me/notifications", handlers.GetMyNotifications)
		protected.PUT("/me/notifications", handlers.UpdateMyNotifications)
		protected.GET("/me/credits", handlers.GetMyCredits)
		protected.GET("/topup", handlers.GetTopUp)
		protected.POST("/topups", importLimit, handlers.CreateTopUp)
		protected.GET("/topups/:id/proof", handlers.GetMyTopUpProof)
		protected.POST(
			"/me/verify-delete-password",
			handlers.VerifyDeleteAccountPassword,
		)

		protected.DELETE(
			"/me",
			handlers.DeleteMe,
		)

		// Website Builder (WEBSITE-BUILDER.md in the frontend repository).
		protected.GET("/sites", handlers.GetSites)
		protected.POST("/sites", importLimit, handlers.CreateSite)
		protected.GET("/sites/slug-available", handlers.SiteSlugAvailable)
		protected.GET("/sites/:id", handlers.GetSite)
		protected.GET("/sites/:id/messages", handlers.GetSiteMessages)
		protected.PUT("/sites/:id/messages/:messageId/shown", handlers.SetSiteMessageShown)
		protected.PATCH("/sites/:id", handlers.UpdateSite)
		protected.DELETE("/sites/:id", handlers.DeleteSite)
		protected.POST("/sites/:id/questions", chatLimit, handlers.SiteQuestions)
		protected.POST("/sites/:id/brief", chatLimit, handlers.SiteBrief)
		protected.POST("/sites/:id/images", importLimit, handlers.UploadSiteImage)
		protected.DELETE("/sites/:id/images", handlers.DeleteSiteImage)
		protected.POST("/sites/:id/runs", executionLimit, handlers.StartSiteRun)
		protected.GET("/sites/:id/runs/:runId", handlers.GetSiteRun)
		protected.GET("/sites/:id/runs/:runId/events", handlers.SiteRunEvents)
		protected.POST("/sites/:id/runs/:runId/cancel", handlers.CancelSiteRun)
		protected.POST("/sites/:id/versions/:number/restore", handlers.RestoreSiteVersion)
		protected.GET("/sites/:id/versions/:number/files", handlers.SiteVersionFiles)
		protected.GET("/sites/:id/versions/:number/file", handlers.SiteVersionFile)
		protected.GET("/sites/:id/preview", handlers.SitePreview)
		protected.POST("/sites/:id/publish", handlers.PublishSite)
		protected.POST("/sites/:id/unpublish", handlers.UnpublishSite)

		// ========================================================
		// TASKS
		// ========================================================

		protected.GET(
			"/tasks",
			handlers.GetTasks,
		)

		protected.GET(
			"/tasks/:id",
			handlers.GetTask,
		)

		protected.POST(
			"/tasks",
			handlers.CreateTask,
		)

		protected.PATCH(
			"/tasks/:id",
			handlers.UpdateTask,
		)

		protected.DELETE(
			"/tasks/:id",
			handlers.DeleteTask,
		)

		protected.GET(
			"/tasks/:id/messages",
			handlers.GetTaskMessages,
		)

		protected.POST(
			"/tasks/:id/messages",
			chatLimit,
			handlers.AddTaskMessage,
		)

		protected.GET(
			"/tasks/:id/attachments/:attachmentId",
			handlers.GetTaskAttachment,
		)

	}

	// ============================================================
	// ADMIN
	// ============================================================

	admin := api.Group("/admin")

	// ============================================================
	// ADMIN LOGIN
	// ============================================================

	admin.POST(
		"/login",
		adminLoginLimit,
		handlers.AdminLogin,
	)

	admin.POST(
		"/refresh",
		refreshLimit,
		handlers.AdminRefresh,
	)

	admin.POST(
		"/logout",
		handlers.AdminLogout,
	)

	// ============================================================
	// ADMIN PROTECTED ROUTES
	// ============================================================

	admin.Use(
		middleware.AuthMiddleware(),
		middleware.AdminMiddleware(),
	)

	// The agent features that left the person's app (routes_admin_features.go).
	registerBackgroundFeatures(admin, importLimit, executionLimit, chatLimit)

	{
		admin.GET(
			"/logs",
			handlers.AdminGetAuditLogs,
		)

		// FEEDBACK MANAGEMENT
		// WEBSITE BUILDER: who is building now, and every website made
		admin.GET("/site-runs/active", handlers.AdminGetActiveSiteRuns)
		admin.GET("/sites", handlers.AdminGetSites)
		admin.POST("/sites/:id/preview", handlers.AdminSitePreview)
		admin.PATCH("/sites/:id/showcase", handlers.AdminSetSiteShowcase)
		admin.PATCH("/sites/:id", handlers.AdminUpdateSite)
		admin.POST("/sites/:id/publish", handlers.AdminPublishSite)
		admin.POST("/sites/:id/unpublish", handlers.AdminUnpublishSite)
		admin.DELETE("/sites/:id", handlers.AdminDeleteSite)
		admin.GET("/site-logs", handlers.AdminGetSiteLogs)

		admin.GET("/feedback", handlers.AdminGetFeedback)
		admin.PATCH("/feedback/:id/status", handlers.AdminUpdateFeedbackStatus)
		admin.POST("/feedback/:id/replies", handlers.AdminReplyFeedback)
		admin.DELETE("/feedback/:id", handlers.AdminDeleteFeedback)
		admin.GET("/feedback/:id/attachment", handlers.AdminGetFeedbackAttachment)

		admin.GET(
			"/agents",
			handlers.AdminGetAgents,
		)

		admin.GET(
			"/users",
			handlers.AdminGetUsers,
		)

		admin.GET(
			"/tasks",
			handlers.AdminGetTasks,
		)

		// GLOBAL AI MODEL CATALOG
		// Only verified admins can manage models provided by the system.
		admin.GET(
			"/ai/models",
			handlers.AdminGetSystemAIModels,
		)
		admin.POST(
			"/ai/models",
			handlers.AdminCreateSystemAIModel,
		)
		admin.PATCH(
			"/ai/models/:id",
			handlers.AdminUpdateSystemAIModel,
		)
		admin.DELETE(
			"/ai/models/:id",
			handlers.AdminDeleteSystemAIModel,
		)

		admin.POST(
			"/users",
			handlers.AdminCreateUser,
		)

		admin.PUT(
			"/users/:id",
			handlers.AdminUpdateUser,
		)

		admin.DELETE(
			"/users/:id",
			handlers.AdminDeleteUser,
		)
		admin.PATCH("/users/:id/premium", handlers.AdminSetUserPremium)
		admin.PATCH("/users/:id/credits", handlers.AdminChangeCredits)
		admin.PATCH("/users/:id/promo", handlers.AdminSetPromo)
		admin.GET("/usage", handlers.AdminUsage)
		admin.GET("/topups", handlers.AdminListTopUps)
		admin.GET("/topups/:id/proof", handlers.AdminGetTopUpProof)
		admin.PATCH("/topups/:id", handlers.AdminReviewTopUp)
		admin.GET("/topup-settings", handlers.AdminGetTopUpSettings)
		admin.PUT("/topup-settings", handlers.AdminSaveTopUpSettings)
		admin.PATCH("/users/:id/restore", handlers.AdminRestoreUser)

		// ========================================================
		// MAINTENANCE MODE
		// ========================================================

		admin.PUT(
			"/settings/maintenance",
			handlers.UpdateMaintenanceStatus,
		)
	}
}
