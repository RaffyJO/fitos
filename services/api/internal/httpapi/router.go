// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"fmt"
	"log/slog"
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// NewRouter builds the HTTP surface. Dependencies are passed in explicitly;
// nothing is read from a global.
func NewRouter(cfg *config.Config, log *slog.Logger, st *store.Store, auth *service.Auth, garminService *service.GarminService, aiService *service.AIService) (*gin.Engine, error) {
	switch cfg.AppEnv {
	case "production":
		gin.SetMode(gin.ReleaseMode)
	case "test":
		gin.SetMode(gin.TestMode)
	default:
		gin.SetMode(gin.DebugMode)
	}

	r := gin.New()
	r.HandleMethodNotAllowed = true
	r.RedirectTrailingSlash = false
	r.RedirectFixedPath = false

	// Trusting X-Forwarded-For by default would let any client choose the
	// address used for rate limiting. Only configured proxies are believed.
	if err := r.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, fmt.Errorf("httpapi: configure trusted proxies: %w", err)
	}

	r.Use(
		Recovery(log),
		WithRequestID(),
		AccessLog(log),
		SecurityHeaders(),
	)

	h := NewHandlers(cfg, log, st, auth, garminService, aiService)
	limiter := NewRateLimiter(cfg.AuthRateLimit)
	aiLimiter := NewRateLimiter(cfg.AIRateLimit)

	r.GET("/healthz", h.health)
	r.GET("/readyz", h.ready)

	api := r.Group("/api/v1")
	api.Use(
		OriginCheck(cfg.PublicURL),
		Authenticate(st, cfg.CookieName),
		APIAuth(st),
		RequireScope(),
		CSRF(cfg),
	)

	api.GET("/config", h.publicConfig)

	authGroup := api.Group("/auth")
	authGroup.POST("/register", RateLimit(limiter, "register"), h.register)
	authGroup.POST("/login", RateLimit(limiter, "login"), h.login)
	authGroup.POST("/logout", h.logout)
	authGroup.GET("/me", RequireAuth(), h.currentUser)
	authGroup.POST("/logout-all", RequireAuth(), h.logoutAll)

	meGroup := api.Group("/me", RequireAuth())
	meGroup.GET("/settings", h.getSettings)
	meGroup.PATCH("/settings", h.patchSettings)

	api.GET("/exercises", RequireAuth(), h.listExercises)
	api.GET("/exercises/:id", RequireAuth(), h.getExercise)

	routines := api.Group("/routines", RequireAuth())
	routines.GET("", h.listRoutines)
	routines.POST("", h.createRoutine)
	routines.GET("/:id", h.getRoutine)
	routines.PUT("/:id", h.updateRoutine)
	routines.DELETE("/:id", h.deleteRoutine)

	api.GET("/schedule", RequireAuth(), h.getSchedule)
	api.PUT("/schedule", RequireAuth(), h.putSchedule)

	api.GET("/calendar", RequireAuth(), h.getCalendar)
	api.PUT("/calendar/:date", RequireAuth(), h.putCalendarDay)
	api.DELETE("/calendar/:date", RequireAuth(), h.deleteCalendarDay)

	workouts := api.Group("/workouts", RequireAuth())
	workouts.GET("", h.listWorkouts)
	workouts.POST("", h.startWorkout)
	// Static siblings of :id. Gin prioritises static segments, so these do not
	// collide with the parameterised routes below.
	workouts.GET("/active", h.activeWorkout)
	workouts.GET("/stats/monthly", h.monthlyWorkoutStats)
	workouts.GET("/:id", h.getWorkout)
	workouts.PUT("/:id", h.saveWorkout)
	workouts.DELETE("/:id", h.deleteWorkout)
	workouts.GET("/:id/summary", h.workoutSummary)
	workouts.POST("/:id/pause", h.pauseWorkout)
	workouts.POST("/:id/resume", h.resumeWorkout)
	workouts.POST("/:id/finish", h.finishWorkout)
	workouts.POST("/:id/discard", h.discardWorkout)

	bodyweight := api.Group("/bodyweight", RequireAuth())
	bodyweight.GET("", h.listBodyWeight)
	bodyweight.POST("", h.saveBodyWeight)
	bodyweight.DELETE("/:id", h.deleteBodyWeight)

	stats := api.Group("/stats", RequireAuth())
	stats.GET("/overview", h.statsOverview)
	stats.GET("/analytics", h.statsAnalytics)
	stats.GET("/records", h.statsRecords)
	stats.GET("/progression", h.statsProgression)
	stats.GET("/consistency", h.statsConsistency)

	garmin := api.Group("/garmin", RequireAuth())
	garmin.GET("", h.garminOverview)
	garmin.PUT("/key", h.garminConnect)
	garmin.DELETE("", h.garminDisconnect)
	garmin.POST("/sync", h.garminSync)
	garmin.POST("/backfill", h.garminBackfill)
	garmin.GET("/runs", h.garminRuns)

	admin := api.Group("/admin", RequireAuth(), RequireOwner())
	admin.GET("/invites", h.listInvites)
	admin.POST("/invites", h.createInvite)
	admin.DELETE("/invites/:id", h.deleteInvite)

	ai := api.Group("/ai", RequireAuth())
	ai.GET("", h.aiOverview)
	ai.PUT("/provider", h.aiConfigure)
	ai.POST("/provider/check", h.aiRecheck)
	ai.DELETE("/provider", h.aiDisconnect)

	ai.GET("/conversations", h.aiConversations)
	ai.POST("/conversations", RateLimit(aiLimiter, "ai_chat"), h.aiStartConversation)
	ai.GET("/conversations/:id/messages", h.aiMessages)
	ai.POST("/conversations/:id/messages", RateLimit(aiLimiter, "ai_chat"), h.aiSendMessage)
	ai.DELETE("/conversations/:id", h.aiDeleteConversation)

	ai.GET("/reports", h.aiReports)
	ai.POST("/reports", RateLimit(aiLimiter, "ai_report"), h.aiGenerateReport)
	ai.GET("/reports/:id", h.aiReport)

	ai.GET("/proposals", h.aiProposals)
	ai.POST("/proposals/:id/approve", h.aiApproveProposal)
	ai.POST("/proposals/:id/discard", h.aiDiscardProposal)

	goals := api.Group("/goals", RequireAuth())
	goals.GET("", h.listGoals)
	goals.POST("", h.createGoal)
	goals.DELETE("/:id", h.deleteGoal)

	// Token management stays in the browser: RequireSessionOnly refuses a token.
	tokens := api.Group("/tokens", RequireAuth(), RequireSessionOnly())
	tokens.GET("", h.listAPITokens)
	tokens.POST("", h.createAPIToken)
	tokens.DELETE("/:id", h.revokeAPIToken)

	r.NoRoute(func(c *gin.Context) {
		abortProblem(c, http.StatusNotFound, "not_found", "resource not found")
	})
	r.NoMethod(func(c *gin.Context) {
		abortProblem(c, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed for this route")
	})

	return r, nil
}
