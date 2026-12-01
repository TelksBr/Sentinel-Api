package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"api-v2/internal/cron"
	"api-v2/internal/handlers"
	"api-v2/internal/services"

	"github.com/gin-gonic/gin"
)

type testCronjob struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	ExecTime string `json:"exec_time"`
	Executed bool   `json:"executed"`
}

func readTestCronjobs(cronFile string) ([]testCronjob, error) {
	data, err := os.ReadFile(cronFile)
	if err != nil {
		return nil, err
	}
	var jobs []testCronjob
	if err := json.Unmarshal(data, &jobs); err != nil {
		return nil, err
	}
	return jobs, nil
}

func setupV2RayTestEnv(t *testing.T) (*services.V2RayService, *cron.CronjobService, string, func()) {
	gin.SetMode(gin.TestMode)
	tmpDir := t.TempDir()

	// Configurar arquivo de cronjob temporário
	cronFile := filepath.Join(tmpDir, "cronjobs.json")
	_ = os.WriteFile(cronFile, []byte("[]"), 0644)
	os.Setenv("SENTINEL_CRONJOBS_FILE", cronFile)

	// Criar config.json temporário
	configPath := filepath.Join(tmpDir, "config.json")
	initialConfig := `{
		"inbounds": [
			{
				"tag": "inbound-sshplus",
				"protocol": "vless",
				"settings": {
					"clients": []
				}
			}
		]
	}`
	_ = os.WriteFile(configPath, []byte(initialConfig), 0644)

	v2rayService := services.NewV2RayService()
	v2rayService.SetConfigPath(configPath)

	sshService := services.NewSSHService()
	cronService := cron.NewCronjobService(sshService, v2rayService)

	cleanup := func() {
		os.Unsetenv("SENTINEL_CRONJOBS_FILE")
	}

	return v2rayService, cronService, cronFile, cleanup
}

func TestV2RayHandlers_LifecycleAndCronjob(t *testing.T) {
	v2rayService, cronService, cronFile, cleanup := setupV2RayTestEnv(t)
	defer cleanup()

	h := handlers.NewV2RayHandlers(v2rayService, cronService)

	r := gin.New()
	v2ray := r.Group("/v2ray_user")
	{
		v2ray.POST("", h.CreateUsers)
		v2ray.PUT("/:uuid", h.UpdateValidate)
		v2ray.POST("/delete", h.DeleteUsers)
		v2ray.POST("/delete_all", h.DeleteAllUsers)
	}
	r.POST("/v2ray/test", h.CreateTestUser)

	testUUID := "550e8400-e29b-41d4-a716-446655440055"

	// 1. Criar usuário de teste via POST /v2ray/test
	testBody := []map[string]interface{}{
		{
			"uuid":            testUUID,
			"expiration_date": time.Now().Add(2 * time.Hour).Format(time.RFC3339),
		},
	}
	bodyJSON, _ := json.Marshal(testBody)
	req := httptest.NewRequest("POST", "/v2ray/test", bytes.NewReader(bodyJSON))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 em /v2ray/test, obteve %d: %s", w.Code, w.Body.String())
	}

	// Verificar se o cronjob foi agendado
	activeJobs, err := readTestCronjobs(cronFile)
	if err != nil {
		t.Fatalf("erro ao buscar cronjobs: %v", err)
	}
	foundJob := false
	for _, j := range activeJobs {
		if j.ID == testUUID && j.Type == "v2ray" && !j.Executed {
			foundJob = true
			break
		}
	}
	if !foundJob {
		t.Errorf("Cronjob de teste para V2Ray %s não foi encontrado no cronjobs.json", testUUID)
	}

	// 2. Renovar usuário via PUT /v2ray_user/:uuid -> deve remover o cronjob de teste
	updateBody := map[string]interface{}{
		"validate": 30,
	}
	upJSON, _ := json.Marshal(updateBody)
	reqUp := httptest.NewRequest("PUT", "/v2ray_user/"+testUUID, bytes.NewReader(upJSON))
	reqUp.Header.Set("Content-Type", "application/json")
	wUp := httptest.NewRecorder()
	r.ServeHTTP(wUp, reqUp)

	if wUp.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 em PUT /v2ray_user/:uuid, obteve %d: %s", wUp.Code, wUp.Body.String())
	}

	// Verificar se o cronjob foi removido após renovação
	activeAfterRenew, err := readTestCronjobs(cronFile)
	if err != nil {
		t.Fatalf("erro ao buscar cronjobs após renovação: %v", err)
	}
	for _, j := range activeAfterRenew {
		if j.ID == testUUID && !j.Executed {
			t.Errorf("Cronjob de teste para %s deveria ter sido removido na renovação", testUUID)
		}
	}

	// 3. Deletar usuário via POST /v2ray_user/delete
	delBody := map[string]interface{}{
		"uuids": []string{testUUID},
	}
	delJSON, _ := json.Marshal(delBody)
	reqDel := httptest.NewRequest("POST", "/v2ray_user/delete", bytes.NewReader(delJSON))
	reqDel.Header.Set("Content-Type", "application/json")
	wDel := httptest.NewRecorder()
	r.ServeHTTP(wDel, reqDel)

	if wDel.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 em POST /v2ray_user/delete, obteve %d: %s", wDel.Code, wDel.Body.String())
	}
}
