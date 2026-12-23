package handlers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"api-v2/internal/cron"
	"api-v2/internal/handlers"
	"api-v2/internal/models"
	"api-v2/internal/services"
	"api-v2/internal/utils"

	"github.com/gin-gonic/gin"
)

func setupTestRouter(t *testing.T) (*gin.Engine, *services.SSHService, func()) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	tempDir, err := os.MkdirTemp("", "ssh_handler_test_*")
	if err != nil {
		t.Fatalf("Erro ao criar temp dir: %v", err)
	}

	cronFile := filepath.Join(tempDir, "cronjobs.json")
	if err := os.WriteFile(cronFile, []byte("[]"), 0644); err != nil {
		t.Fatalf("Erro ao criar arquivo temporário de cron: %v", err)
	}
	previousCronFile, hadPreviousCronFile := os.LookupEnv("SENTINEL_CRONJOBS_FILE")
	if err := os.Setenv("SENTINEL_CRONJOBS_FILE", cronFile); err != nil {
		t.Fatalf("Erro ao configurar arquivo temporário de cron: %v", err)
	}

	initialPasswd := `root:x:0:0:root:/root:/bin/bash
sshd:x:105:65534::/run/sshd:/usr/sbin/nologin
expired_user:x:1001:1001::/nonexistent:/bin/false
`
	initialShadow := `root:$6$salt$hash:19800:0:99999:7:::
sshd:*:19800:0:99999:7:::
expired_user:$6$salt$userhash:19800:0:99999:7::1000:
`
	initialGroup := `root:x:0:
expired_user:x:1001:
`
	initialGShadow := `root:*::
expired_user:!::
`
	_ = os.WriteFile(filepath.Join(tempDir, "passwd"), []byte(initialPasswd), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "shadow"), []byte(initialShadow), 0640)
	_ = os.WriteFile(filepath.Join(tempDir, "group"), []byte(initialGroup), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "gshadow"), []byte(initialGShadow), 0640)

	store := utils.NewUnixStore(tempDir)
	sshService := services.NewSSHService()
	sshService.SetStore(store)

	v2rayService := services.NewV2RayService()
	cronService := cron.NewCronjobService(sshService, v2rayService)

	sshHandlers := handlers.NewSSHHandlers(sshService, cronService)

	r := gin.New()
	user := r.Group("/user")
	{
		user.POST("", sshHandlers.CreateUsers)
		user.PUT("/:username", sshHandlers.UpdateUser)
		user.POST("/delete", sshHandlers.DeleteUsers)
		user.POST("/test", sshHandlers.CreateTestUser)
		user.POST("/delete_expired", sshHandlers.DeleteExpiredUsers)
		user.POST("/delete_all", sshHandlers.DeleteAllUsers)
	}

	ssh := r.Group("/ssh_user")
	{
		ssh.POST("", sshHandlers.CreateUsers)
		ssh.PUT("/:username", sshHandlers.UpdateUser)
		ssh.POST("/test", sshHandlers.CreateTestUser)
		ssh.POST("/delete_expired", sshHandlers.DeleteExpiredUsers)
		ssh.POST("/delete_all", sshHandlers.DeleteAllUsers)
	}

	utils.ProcessKillDisabled = true

	cleanup := func() {
		utils.ProcessKillDisabled = false
		if hadPreviousCronFile {
			_ = os.Setenv("SENTINEL_CRONJOBS_FILE", previousCronFile)
		} else {
			_ = os.Unsetenv("SENTINEL_CRONJOBS_FILE")
		}
		_ = os.RemoveAll(tempDir)
	}

	return r, sshService, cleanup
}

func TestSSHHandlers_DeleteExpiredUsers(t *testing.T) {
	router, _, cleanup := setupTestRouter(t)
	defer cleanup()

	req, _ := http.NewRequest(http.MethodPost, "/ssh_user/delete_expired", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK, obteve %d: %s", w.Code, w.Body.String())
	}

	var resp models.SSHUserCreateResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Erro ao desserializar resposta JSON: %v", err)
	}

	if resp.Error {
		t.Errorf("Esperava resp.Error == false, obteve true (%s)", resp.Message)
	}

	if resp.TotalDeleted != 1 {
		t.Errorf("Esperava 1 usuário deletado, obteve %d", resp.TotalDeleted)
	}

	if len(resp.Details) != 1 || resp.Details[0].Username != "expired_user" {
		t.Errorf("Detalhes da resposta inesperados: %v", resp.Details)
	}
}

func TestSSHHandlers_UpdateUserLimit(t *testing.T) {
	router, sshService, cleanup := setupTestRouter(t)
	defer cleanup()

	// 1. Atualizar limite de expired_user para 4
	payload := `{"limit": 4}`
	req, _ := http.NewRequest(http.MethodPut, "/ssh_user/expired_user", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK, obteve %d: %s", w.Code, w.Body.String())
	}

	var resp models.SSHUserResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Erro ao desserializar resposta JSON: %v", err)
	}

	if !resp.Success {
		t.Errorf("Esperava resp.Success == true, obteve false: %s", resp.Message)
	}

	// 2. Verificar se o limite foi persistido no store
	limit, exists := sshService.GetStore().GetUserLimit("expired_user")
	if !exists || limit != 4 {
		t.Errorf("Esperava limite 4 no store, obteve %d (exists=%v)", limit, exists)
	}

	// 3. Testar limite inválido (< 0)
	reqBad, _ := http.NewRequest(http.MethodPut, "/ssh_user/expired_user", strings.NewReader(`{"limit": -1}`))
	reqBad.Header.Set("Content-Type", "application/json")
	wBad := httptest.NewRecorder()
	router.ServeHTTP(wBad, reqBad)

	if wBad.Code != http.StatusBadRequest {
		t.Errorf("Esperava status 400 Bad Request para limite negativo, obteve %d", wBad.Code)
	}
}

func TestSSHHandlers_CreateTestUserWithLimit(t *testing.T) {
	router, sshService, cleanup := setupTestRouter(t)
	defer cleanup()

	// 1. Criar usuário de teste com limite 2
	payload := `{"username": "testlimituser", "password": "senhaForte123", "time": 2, "limit": 2}`
	req, _ := http.NewRequest(http.MethodPost, "/ssh_user/test", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK, obteve %d: %s", w.Code, w.Body.String())
	}

	var resp models.SSHUserCreateResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("Erro ao desserializar resposta JSON: %v", err)
	}

	if resp.Error || len(resp.Details) != 1 || !resp.Details[0].Success {
		t.Fatalf("Erro ao criar usuário de teste: %v", resp)
	}

	// 2. Verificar se o limite 2 foi persistido no store
	limit, exists := sshService.GetStore().GetUserLimit("testlimituser")
	if !exists || limit != 2 {
		t.Errorf("Esperava limite 2 no store para testlimituser, obteve %d (exists=%v)", limit, exists)
	}

	// 3. Testar limite inválido (< 0) na rota de teste
	badPayload := `{"username": "badtestuser", "password": "senhaForte123", "time": 2, "limit": -1}`
	reqBad, _ := http.NewRequest(http.MethodPost, "/ssh_user/test", strings.NewReader(badPayload))
	reqBad.Header.Set("Content-Type", "application/json")
	wBad := httptest.NewRecorder()
	router.ServeHTTP(wBad, reqBad)

	if wBad.Code != http.StatusBadRequest {
		t.Errorf("Esperava status 400 Bad Request para limite negativo no teste, obteve %d", wBad.Code)
	}
}

func TestUserHandlers_UnifiedOperations(t *testing.T) {
	router, sshService, cleanup := setupTestRouter(t)
	defer cleanup()

	uuidV2 := "550e8400-e29b-41d4-a716-446655440001"
	uuidHybrid := "550e8400-e29b-41d4-a716-446655440002"

	// 1. Criar os 3 tipos de contas em uma única requisição POST /user
	createPayload := `[
		{
			"username": "clientessh",
			"password": "senhaForte123",
			"validate": 30,
			"limit": 3
		},
		{
			"username": "clientev2",
			"uuid": "` + uuidV2 + `",
			"validate": 30,
			"limit": 1
		},
		{
			"username": "clientehyb",
			"password": "senhaForte123",
			"uuid": "` + uuidHybrid + `",
			"validate": 45,
			"limit": 2
		}
	]`

	req, _ := http.NewRequest(http.MethodPost, "/user", strings.NewReader(createPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK na criação unificada, obteve %d: %s", w.Code, w.Body.String())
	}

	// 2. Inspecionar o UnixStore
	store := sshService.GetStore()

	// V2Ray-only: deve ter shell /usr/sbin/nologin, hash ! e UUID no GECOS
	pIdxV2, existsV2 := store.GetPasswdEntry("clientev2")
	if !existsV2 {
		t.Fatalf("clientev2 não encontrado no store")
	}
	if pIdxV2.Shell != "/usr/sbin/nologin" {
		t.Errorf("clientev2 deveria ter shell /usr/sbin/nologin, obteve %s", pIdxV2.Shell)
	}
	if utils.ParseUUIDGECOS(pIdxV2.GECOS) != uuidV2 {
		t.Errorf("clientev2 GECOS deveria conter UUID %s, obteve %s", uuidV2, pIdxV2.GECOS)
	}
	sIdxV2, existsShV2 := store.GetShadowEntry("clientev2")
	if !existsShV2 || !strings.HasPrefix(sIdxV2.PasswordHash, "$6$") {
		t.Errorf("clientev2 shadow deveria ter hash SHA-512 não-travado ($6$...) para compatibilidade com VTProxy, obteve %v", sIdxV2.PasswordHash)
	}

	// Híbrido: deve ter shell /bin/false, UUID + limit no GECOS
	pIdxHyb, existsHyb := store.GetPasswdEntry("clientehyb")
	if !existsHyb {
		t.Fatalf("clientehyb não encontrado no store")
	}
	if pIdxHyb.Shell != "/bin/false" {
		t.Errorf("clientehyb deveria ter shell /bin/false, obteve %s", pIdxHyb.Shell)
	}
	if utils.ParseUUIDGECOS(pIdxHyb.GECOS) != uuidHybrid {
		t.Errorf("clientehyb GECOS deveria conter UUID %s, obteve %s", uuidHybrid, pIdxHyb.GECOS)
	}
	if utils.ParseLimitGECOS(pIdxHyb.GECOS) != 2 {
		t.Errorf("clientehyb GECOS deveria ter limite 2, obteve %d", utils.ParseLimitGECOS(pIdxHyb.GECOS))
	}

	// 3. Atualizar via PUT /user/:uuid usando o UUID na URL
	updatePayload := `{"limit": 5, "validate": 60}`
	reqUp, _ := http.NewRequest(http.MethodPut, "/user/"+uuidHybrid, strings.NewReader(updatePayload))
	reqUp.Header.Set("Content-Type", "application/json")
	wUp := httptest.NewRecorder()
	router.ServeHTTP(wUp, reqUp)

	if wUp.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK no PUT por UUID, obteve %d: %s", wUp.Code, wUp.Body.String())
	}

	// Verificar se limite foi atualizado e UUID preservado
	pIdxHybUpdated, _ := store.GetPasswdEntry("clientehyb")
	if utils.ParseLimitGECOS(pIdxHybUpdated.GECOS) != 5 {
		t.Errorf("Limite deveria ter sido atualizado para 5, obteve %d", utils.ParseLimitGECOS(pIdxHybUpdated.GECOS))
	}
	if utils.ParseUUIDGECOS(pIdxHybUpdated.GECOS) != uuidHybrid {
		t.Errorf("UUID deveria ter sido preservado no GECOS, obteve %s", pIdxHybUpdated.GECOS)
	}

	// 4. Deletar por UUID via POST /user/delete
	deletePayload := `["` + uuidV2 + `"]`
	reqDel, _ := http.NewRequest(http.MethodPost, "/user/delete", strings.NewReader(deletePayload))
	reqDel.Header.Set("Content-Type", "application/json")
	wDel := httptest.NewRecorder()
	router.ServeHTTP(wDel, reqDel)

	if wDel.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK na deleção por UUID, obteve %d: %s", wDel.Code, wDel.Body.String())
	}

	// Confirmar remoção de clientev2
	if _, stillExists := store.GetPasswdEntry("clientev2"); stillExists {
		t.Errorf("clientev2 ainda existe após deleção por UUID")
	}
}

func TestUserHandlers_TestAccountRenewalAndAutoCleanup(t *testing.T) {
	router, sshService, cleanup := setupTestRouter(t)
	defer cleanup()

	store := sshService.GetStore()
	uuidTest := "550e8400-e29b-41d4-a716-446655440099"

	// 1. Criar teste V2Ray-only enviando apenas uuid e time (sem username prévio)
	testPayload := `{"uuid": "` + uuidTest + `", "time": 2}`
	reqTest, _ := http.NewRequest(http.MethodPost, "/user/test", strings.NewReader(testPayload))
	reqTest.Header.Set("Content-Type", "application/json")
	wTest := httptest.NewRecorder()
	router.ServeHTTP(wTest, reqTest)

	if wTest.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK na criação de teste V2Ray, obteve %d: %s", wTest.Code, wTest.Body.String())
	}

	// 2. Verificar que conta Linux foi criada com username auto-gerado v2ray_550e8400
	expectedUsername := "v2ray_550e8400"
	pEntry, pExists := store.GetPasswdEntry(expectedUsername)
	if !pExists {
		t.Fatalf("Conta Linux auto-gerada %s não foi encontrada", expectedUsername)
	}
	if pEntry.Shell != "/usr/sbin/nologin" {
		t.Errorf("Conta de teste V2Ray deveria ter shell /usr/sbin/nologin, obteve %s", pEntry.Shell)
	}
	if utils.ParseUUIDGECOS(pEntry.GECOS) != uuidTest {
		t.Errorf("GECOS deveria ter UUID %s, obteve %s", uuidTest, pEntry.GECOS)
	}

	// 3. Renovar a conta de teste via PUT /user/:uuid adicionando 30 dias de validade
	renewPayload := `{"validate": 30}`
	reqRenew, _ := http.NewRequest(http.MethodPut, "/user/"+uuidTest, strings.NewReader(renewPayload))
	reqRenew.Header.Set("Content-Type", "application/json")
	wRenew := httptest.NewRecorder()
	router.ServeHTTP(wRenew, reqRenew)

	if wRenew.Code != http.StatusOK {
		t.Fatalf("Esperava status 200 OK na renovação do teste, obteve %d: %s", wRenew.Code, wRenew.Body.String())
	}

	// Verificar se validade no shadow foi estendida para 30 dias
	sEntry, sExists := store.GetShadowEntry(expectedUsername)
	if !sExists {
		t.Fatalf("Shadow não encontrado para %s", expectedUsername)
	}
	if sEntry.ExpireDays == "" {
		t.Errorf("ExpireDays não deveria ser vazio após renovação")
	}
}
