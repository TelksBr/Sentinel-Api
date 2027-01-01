package routes

import (
	"net/http"
	"os"
	"time"

	"api-v2/internal/cron"
	"api-v2/internal/handlers"
	"api-v2/internal/middleware"
	"api-v2/internal/services"

	"github.com/gin-gonic/gin"
)

const (
	onlinesPath   = "/onlines"
	resourcesPath = "/system/resources"
)

func publicMonitorCORS(c *gin.Context) {
	// FullPath só identifica rotas registradas, inclusive no preflight.
	switch c.FullPath() {
	case onlinesPath, resourcesPath:
		c.Header("Access-Control-Allow-Origin", "*")
	}
	c.Next()
}

func monitorPreflight(c *gin.Context) {
	c.Header("Access-Control-Allow-Methods", "GET")
	c.Header("Access-Control-Allow-Headers", "Cache-Control, Pragma")
	c.Header("Access-Control-Max-Age", "600")
	c.Status(http.StatusNoContent)
}

// SetupRoutes configura todas as rotas da API
func SetupRoutes(sshService *services.SSHService, v2rayService *services.V2RayService, monitorService *services.MonitorService, cronService *cron.CronjobService, authMiddleware *middleware.AuthMiddleware, version ...string) *gin.Engine {
	apiVersion := "dev"
	if len(version) > 0 && version[0] != "" {
		apiVersion = version[0]
	}

	// Configurar Gin
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	if os.Getenv("SENTINEL_LOG_SILENT") != "true" {
		r.Use(gin.Logger())
	}
	r.Use(gin.Recovery(), publicMonitorCORS)

	// Rate limiter global: 60 requests/min por IP
	rateLimiter := middleware.NewRateLimiter(60, 1*time.Minute)
	r.Use(rateLimiter.Middleware())

	// Handlers
	sshHandlers := handlers.NewSSHHandlers(sshService, cronService, v2rayService)
	v2rayHandlers := handlers.NewV2RayHandlers(v2rayService, cronService)
	monitorHandlers := handlers.NewMonitorHandlers(monitorService)

	// Rota de health check (pública)
	r.GET("/", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"message": "🟢 API running !",
			"version": apiVersion,
		})
	})

	// Rota de versão (pública)
	r.GET("/version", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"version": apiVersion,
		})
	})

	// Rotas públicas (sem autenticação) — mantidas públicas para evitar
	// exposição do token em frontends com hardcode
	r.GET(onlinesPath, monitorHandlers.GetOnlineUsers)
	r.OPTIONS(onlinesPath, monitorPreflight)
	r.GET(resourcesPath, monitorHandlers.GetSystemResources)
	r.OPTIONS(resourcesPath, monitorPreflight)

	// Aplicar middleware de autenticação para rotas protegidas
	authorized := r.Group("/")
	authorized.Use(authMiddleware.Middleware())
	{
		// Rotas Unificadas de Usuários (/user) - Nova arquitetura unificada
		user := authorized.Group("/user")
		{
			user.POST("", sshHandlers.CreateUsers) // POST /user (cria SSH, V2Ray-only ou Híbrido)
			user.POST("/:username/traffic/reset", sshHandlers.ResetTraffic)
			user.PUT("/:username", sshHandlers.UpdateUser)               // PUT /user/:username (aceita username ou UUID)
			user.POST("/delete", sshHandlers.DeleteUsers)                // POST /user/delete (aceita usernames ou UUIDs)
			user.POST("/delete_all", sshHandlers.DeleteAllUsers)         // POST /user/delete_all
			user.POST("/delete_expired", sshHandlers.DeleteExpiredUsers) // POST /user/delete_expired
			user.POST("/test", sshHandlers.CreateTestUser)               // POST /user/test
			user.PUT("/disable/:username", sshHandlers.DisableUser)      // PUT /user/disable/:username
			user.PUT("/enable/:username", sshHandlers.EnableUser)        // PUT /user/enable/:username
		}

		// Rotas SSH (Mantidas como alias transparente para retrocompatibilidade)
		ssh := authorized.Group("/ssh_user")
		{
			ssh.POST("", sshHandlers.CreateUsers)                       // POST /ssh_user
			ssh.PUT("/:username", sshHandlers.UpdateUser)               // PUT /ssh_user/:username
			ssh.POST("/delete", sshHandlers.DeleteUsers)                // POST /ssh_user/delete
			ssh.POST("/delete_all", sshHandlers.DeleteAllUsers)         // POST /ssh_user/delete_all
			ssh.POST("/delete_expired", sshHandlers.DeleteExpiredUsers) // POST /ssh_user/delete_expired
			ssh.POST("/test", sshHandlers.CreateTestUser)               // POST /ssh_user/test
			ssh.PUT("/disable/:username", sshHandlers.DisableUser)      // PUT /ssh_user/disable/:username
			ssh.PUT("/enable/:username", sshHandlers.EnableUser)        // PUT /ssh_user/enable/:username
		}

		// Rotas V2Ray Legadas (Criação e gerenciamento no config.json com reinicialização do serviço Xray)
		v2ray := authorized.Group("/v2ray_user")
		{
			v2ray.POST("", sshHandlers.CreateLegacyV2RayUsers)      // POST /v2ray_user (payload legado, criação unificada)
			v2ray.PUT("/:uuid", sshHandlers.UpdateUser)             // PUT /v2ray_user/:uuid
			v2ray.POST("/delete", sshHandlers.DeleteUsers)          // POST /v2ray_user/delete
			v2ray.POST("/delete_all", sshHandlers.DeleteV2RayUsers) // POST /v2ray_user/delete_all (somente contas com UUID)
			v2ray.POST("/test", sshHandlers.CreateTestUser)         // POST /v2ray_user/test
			v2ray.PUT("/disable/:uuid", v2rayHandlers.DisableUser)  // PUT /v2ray_user/disable/:uuid
			v2ray.PUT("/enable/:uuid", v2rayHandlers.EnableUser)    // PUT /v2ray_user/enable/:uuid
		}

		// Rota de teste V2Ray legada
		authorized.POST("/v2ray/test", sshHandlers.CreateTestUser) // POST /v2ray/test

		// Rotas de Monitoramento protegidas
		authorized.GET("/users/online", monitorHandlers.GetDetailedOnlineUsers) // GET /users/online
	}

	return r
}
