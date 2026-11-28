package web

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/admin"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"go.uber.org/zap"
)

func Router(c config.Config, db *database.DB, log *zap.Logger, services ...*admin.Handler) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if err := r.SetTrustedProxies(c.TrustedProxyCIDRs); err != nil {
		panic("invalid trusted proxy configuration")
	}
	r.Use(func(ctx *gin.Context) {
		id := uuid.NewString()
		ctx.Set("request_id", id)
		ctx.Header("X-Request-ID", id)
		ctx.Header("Cache-Control", "no-store")
		ctx.Header("X-Content-Type-Options", "nosniff")
		ctx.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		start := time.Now()
		defer func() {
			if recover() != nil {
				log.Error("request panic", zap.String("request_id", id))
				ctx.AbortWithStatusJSON(500, gin.H{"error": gin.H{"code": "internal_error", "message": "内部服务错误", "request_id": id}})
			}
			log.Info("http request", zap.String("request_id", id), zap.String("method", ctx.Request.Method), zap.String("path", ctx.Request.URL.Path), zap.Int("status", ctx.Writer.Status()), zap.Duration("duration", time.Since(start)))
		}()
		ctx.Next()
	})
	r.GET("/healthz", func(ctx *gin.Context) { ctx.JSON(http.StatusOK, gin.H{"status": "ok"}) })
	r.GET("/readyz", func(ctx *gin.Context) {
		checkCtx, cancel := context.WithTimeout(ctx.Request.Context(), 2*time.Second)
		defer cancel()
		s, err := ops.CheckState(checkCtx, c, db)
		if err == nil {
			err = db.Read.PingContext(checkCtx)
		}
		if err != nil || !s.ReplayComplete {
			ctx.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready"})
			return
		}
		ctx.JSON(http.StatusOK, gin.H{"status": "ready", "downloads_enabled": s.DownloadsEnabled})
	})
	r.NoRoute(func(ctx *gin.Context) {
		ctx.JSON(http.StatusNotFound, gin.H{"error": gin.H{"code": "not_found", "message": "资源不存在", "request_id": ctx.GetString("request_id")}})
	})
	if len(services) > 0 {
		services[0].Register(r)
		registerSite(r, services[0])
	}
	registerAdmin(r)
	return r
}
