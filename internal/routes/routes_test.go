package routes_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"api-v2/internal/cron"
	"api-v2/internal/middleware"
	"api-v2/internal/routes"
	"api-v2/internal/services"

	"github.com/gin-gonic/gin"
)

func TestPublicMonitorCORS(t *testing.T) {
	router := routes.SetupRoutes(nil, nil, services.NewMonitorService(""), nil, middleware.NewAuthMiddleware("test-api-key"))

	for _, path := range []string{"/onlines", "/system/resources"} {
		for _, origin := range []string{"null", "http://127.0.0.1:5501"} {
			t.Run(path+"/"+origin, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodOptions, path, nil)
				req.Header.Set("Origin", origin)
				req.Header.Set("Access-Control-Request-Method", "GET")
				req.Header.Set("Access-Control-Request-Headers", "cache-control,pragma")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" || w.Header().Get("Access-Control-Allow-Methods") != "GET" {
					t.Fatalf("preflight: status %d, headers %v", w.Code, w.Header())
				}
				allowed := strings.Split(strings.ToLower(w.Header().Get("Access-Control-Allow-Headers")), ",")
				for i := range allowed {
					allowed[i] = strings.TrimSpace(allowed[i])
				}
				if !slices.Contains(allowed, "cache-control") || !slices.Contains(allowed, "pragma") {
					t.Fatalf("cabeçalhos aceitos no preflight: %v", allowed)
				}

				req = httptest.NewRequest(http.MethodGet, path, nil)
				req.Header.Set("Origin", origin)
				req.Header.Set("Cache-Control", "no-cache")
				req.Header.Set("Pragma", "no-cache")
				w = httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "*" || !json.Valid(w.Body.Bytes()) {
					t.Fatalf("GET: status %d, headers %v", w.Code, w.Header())
				}
			})
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/users/online", nil)
	req.Header.Set("Origin", "null")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("rota protegida: status %d, headers %v", w.Code, w.Header())
	}
}

func TestVersionRoutes(t *testing.T) {
	gin.SetMode(gin.TestMode)

	sshService := services.NewSSHService()
	v2rayService := services.NewV2RayService()
	monitorService := services.NewMonitorService(v2rayService.GetConfigPath())
	cronService := cron.NewCronjobService(sshService, v2rayService)
	authMiddleware := middleware.NewAuthMiddleware("test-api-key")

	expectedVersion := "1.2.3"
	router := routes.SetupRoutes(sshService, v2rayService, monitorService, cronService, authMiddleware, expectedVersion)

	t.Run("GET / returns version and message", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("Esperava status 200, obteve %d", w.Code)
		}

		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("Erro ao decodificar JSON: %v", err)
		}

		if resp["message"] != "🟢 API running !" {
			t.Errorf("Esperava message '🟢 API running !', obteve '%v'", resp["message"])
		}

		if resp["version"] != expectedVersion {
			t.Errorf("Esperava version '%s', obteve '%v'", expectedVersion, resp["version"])
		}
	})

	t.Run("GET /version returns version", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "/version", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("Esperava status 200, obteve %d", w.Code)
		}

		var resp map[string]interface{}
		if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
			t.Fatalf("Erro ao decodificar JSON: %v", err)
		}

		if resp["version"] != expectedVersion {
			t.Errorf("Esperava version '%s', obteve '%v'", expectedVersion, resp["version"])
		}
	})
}

func TestDefaultVersionRoute(t *testing.T) {
	gin.SetMode(gin.TestMode)

	sshService := services.NewSSHService()
	v2rayService := services.NewV2RayService()
	monitorService := services.NewMonitorService(v2rayService.GetConfigPath())
	cronService := cron.NewCronjobService(sshService, v2rayService)
	authMiddleware := middleware.NewAuthMiddleware("test-api-key")

	router := routes.SetupRoutes(sshService, v2rayService, monitorService, cronService, authMiddleware)

	req, _ := http.NewRequest("GET", "/version", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Esperava status 200, obteve %d", w.Code)
	}

	var resp map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Erro ao decodificar JSON: %v", err)
	}

	if resp["version"] != "dev" {
		t.Errorf("Esperava version padrão 'dev', obteve '%v'", resp["version"])
	}
}
