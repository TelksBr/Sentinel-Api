package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"api-v2/internal/cron"
	"api-v2/internal/models"
	"api-v2/internal/services"

	"github.com/gin-gonic/gin"
)

// SSHHandlers implementa os handlers unificados de usuários (SSH, V2Ray-only e Híbridos)
type SSHHandlers struct {
	trafficSocket string
	sshService    *services.SSHService
	cronService   *cron.CronjobService
	v2rayService  *services.V2RayService
}

// UserHandlers alias para SSHHandlers
type UserHandlers = SSHHandlers

// NewSSHHandlers cria uma nova instância dos handlers SSH/Usuários
func NewSSHHandlers(sshService *services.SSHService, cronService *cron.CronjobService, v2rayServices ...*services.V2RayService) *SSHHandlers {
	h := &SSHHandlers{
		sshService:  sshService,
		cronService: cronService,
	}
	if len(v2rayServices) > 0 {
		h.v2rayService = v2rayServices[0]
	}
	return h
}

// NewUserHandlers cria uma nova instância de UserHandlers
func NewUserHandlers(sshService *services.SSHService, cronService *cron.CronjobService, v2rayServices ...*services.V2RayService) *UserHandlers {
	return NewSSHHandlers(sshService, cronService, v2rayServices...)
}

// syncV2RayClients mantém o JSON do Xray/V2Ray alinhado aos usuários unificados com UUID.
// O VTProxy consome a conta Unix diretamente e não precisa de restart/reload.
func (h *SSHHandlers) syncV2RayClients(requests []models.UserCreateRequest, created []models.UserResponse) error {
	if h.v2rayService == nil || !h.v2rayService.HasActiveJSONService() {
		return nil
	}
	createdUsers := make(map[string]bool, len(created))
	for _, result := range created {
		if result.Success {
			createdUsers[result.Username] = true
		}
	}
	var clients []models.V2RayUser
	for _, req := range requests {
		if req.UUID == nil || *req.UUID == "" || !createdUsers[req.Username] {
			continue
		}
		days := req.ValidateDays
		if days < 1 {
			days = 1
		}
		expiration := time.Now().UTC().AddDate(0, 0, days).Format(time.RFC3339)
		maxConns := 1
		if req.Limit != nil && *req.Limit > 0 {
			maxConns = *req.Limit
		}
		name, email := req.Username, req.Username
		clients = append(clients, models.V2RayUser{UUID: *req.UUID, ExpirationDate: expiration, Name: &name, Email: &email, MaxConns: &maxConns})
	}
	if len(clients) == 0 {
		return nil
	}
	result := h.v2rayService.CreateUsers(clients)
	if result.Error {
		return fmt.Errorf("usuários Unix criados, mas falhou a sincronização do JSON V2Ray/Xray: %s", result.Message)
	}
	return nil
}

// CreateUsers cria usuários unificados (SSH-only, V2Ray-only ou híbridos)
func (h *SSHHandlers) CreateUsers(c *gin.Context) {
	var users []models.UserCreateRequest
	if err := c.ShouldBindJSON(&users); err != nil {
		HandleBadRequest(c, "Os dados do usuário devem ser um array")
		return
	}

	if len(users) == 0 {
		HandleBadRequest(c, "O array de usuários não pode ser vazio")
		return
	}

	// Validar cada usuário
	for i, user := range users {
		if err := user.Validate(); err != nil {
			HandleValidationError(c, "Dados de usuário inválidos", []models.ValidationError{
				{
					Field:   "users",
					Tag:     "validation",
					Value:   strconv.Itoa(i),
					Message: err.Error(),
				},
			})
			return
		}
	}

	identifiers := make([]string, 0, len(users)*2)
	for _, user := range users {
		identifiers = append(identifiers, user.Username)
		if user.UUID != nil && *user.UUID != "" {
			identifiers = append(identifiers, *user.UUID)
		}
	}

	if _, err := h.cronService.RemovePendingTestCronjobs(identifiers); err != nil {
		HandleError(c, err)
		return
	}

	result := h.sshService.CreateUnifiedUsers(users)
	if err := h.syncV2RayClients(users, result.Details); err != nil {
		result.Error = true
		result.Message = err.Error()
	}
	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// CreateLegacyV2RayUsers preserva o payload legado, mas cria a conta Unix pelo fluxo unificado.
func (h *SSHHandlers) CreateLegacyV2RayUsers(c *gin.Context) {
	var legacy []models.V2RayUser
	if err := c.ShouldBindJSON(&legacy); err != nil || len(legacy) == 0 {
		HandleBadRequest(c, "Envie uma lista válida de usuários V2Ray")
		return
	}
	requests := make([]models.UserCreateRequest, 0, len(legacy))
	for i, user := range legacy {
		if err := user.Validate(); err != nil {
			HandleValidationError(c, "Dados de usuário V2Ray inválidos", []models.ValidationError{{Field: "users", Tag: "validation", Value: strconv.Itoa(i), Message: err.Error()}})
			return
		}
		expiry, err := time.Parse(time.RFC3339, user.ExpirationDate)
		if err != nil || !expiry.After(time.Now()) {
			HandleBadRequest(c, "expiration_date deve ser uma data futura em RFC3339")
			return
		}
		remaining := time.Until(expiry)
		days := int((remaining + 24*time.Hour - 1) / (24 * time.Hour))
		username := "v2ray_" + strings.ReplaceAll(user.UUID, "-", "")[:8]
		limit := 0
		if user.MaxConns != nil && *user.MaxConns > 0 {
			limit = *user.MaxConns
		}
		uuid := user.UUID
		requests = append(requests, models.UserCreateRequest{Username: username, UUID: &uuid, Limit: &limit, TrafficLimitBytes: user.TrafficLimitBytes, ValidateDays: days})
	}
	result := h.sshService.CreateUnifiedUsers(requests)
	if err := h.syncV2RayClients(requests, result.Details); err != nil {
		result.Error = true
		result.Message = err.Error()
	}
	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}
	c.JSON(status, result)
}

// UpdateUser atualiza um usuário (aceita username ou UUID na rota)
func (h *SSHHandlers) UpdateUser(c *gin.Context) {
	identifier := c.Param("username")
	if identifier == "" {
		identifier = c.Param("identifier")
	}
	if identifier == "" {
		identifier = c.Param("uuid")
	}
	if identifier == "" {
		HandleBadRequest(c, "Nome de usuário ou UUID inválido")
		return
	}

	// Resolver para username caso identifier seja um UUID
	username := h.sshService.ResolveUsername(identifier)

	var updateRequest models.UserUpdateRequest
	if err := c.ShouldBindJSON(&updateRequest); err != nil {
		HandleBadRequest(c, "Dados de atualização inválidos")
		return
	}

	if err := updateRequest.Validate(); err != nil {
		HandleValidationError(c, "Dados de atualização inválidos", []models.ValidationError{
			{
				Field:   "update",
				Tag:     "validation",
				Value:   "",
				Message: err.Error(),
			},
		})
		return
	}

	var results []models.UserResponse

	if updateRequest.ValidateDays != nil {
		if _, err := h.cronService.RemovePendingTestCronjobs([]string{identifier, username}); err != nil {
			HandleError(c, err)
			return
		}
	}

	if updateRequest.Password != nil {
		res := h.sshService.UpdatePassword(username, *updateRequest.Password)
		results = append(results, res)
	}

	if updateRequest.ValidateDays != nil {
		res := h.sshService.UpdateValidate(username, *updateRequest.ValidateDays)
		results = append(results, res)
		if res.Success && h.v2rayService != nil && h.v2rayService.HasActiveJSONService() {
			if uuid := h.sshService.ResolveUUID(username); uuid != "" {
				v2res := h.v2rayService.UpdateValidate(uuid, *updateRequest.ValidateDays)
				if !v2res.Success {
					results = append(results, models.UserResponse{Username: username, UUID: uuid, Success: false, Message: "Validade Unix atualizada, mas falhou no JSON: " + v2res.Message})
				}
			}
		}
	}

	if updateRequest.Limit != nil {
		res := h.sshService.UpdateLimit(username, *updateRequest.Limit)
		results = append(results, res)
	}

	if updateRequest.TrafficLimitBytes != nil {
		results = append(results, h.sshService.UpdateTrafficLimit(username, *updateRequest.TrafficLimitBytes))
	}

	if updateRequest.UUID != nil {
		res := h.sshService.UpdateUUID(username, *updateRequest.UUID)
		results = append(results, res)
	}

	if len(results) == 0 {
		HandleBadRequest(c, "Nenhum parâmetro de atualização válido fornecido.")
		return
	}

	// Se só uma operação, retornar formato original para compatibilidade
	if len(results) == 1 {
		status := http.StatusOK
		if !results[0].Success {
			status = http.StatusBadRequest
		}
		c.JSON(status, results[0])
		return
	}

	// Múltiplas operações: verificar se todas tiveram sucesso
	allSuccess := true
	for _, r := range results {
		if !r.Success {
			allSuccess = false
			break
		}
	}

	status := http.StatusOK
	if !allSuccess {
		status = http.StatusBadRequest
	}

	c.JSON(status, gin.H{
		"username": username,
		"success":  allSuccess,
		"details":  results,
	})
}

// DeleteV2RayUsers remove apenas contas com UUID, preservando usuários SSH-only.
func (h *SSHHandlers) DeleteV2RayUsers(c *gin.Context) {
	users, err := h.sshService.ListUsersWithUUID()
	if err != nil {
		HandleError(c, err)
		return
	}
	if len(users) == 0 {
		c.JSON(http.StatusOK, models.UserCreateResponse{Message: "Nenhum usuário V2Ray encontrado", Details: []models.UserResponse{}})
		return
	}
	usernames := make([]string, 0, len(users))
	uuids := make([]string, 0, len(users))
	for _, user := range users {
		usernames = append(usernames, user.Username)
		uuids = append(uuids, user.UUID)
	}
	result := h.sshService.DeleteUsers(usernames)
	if h.v2rayService != nil && h.v2rayService.HasActiveJSONService() {
		jsonResult := h.v2rayService.DeleteUsers(uuids)
		if jsonResult.Error {
			result.Error = true
			result.Message = "Contas Unix removidas, mas houve falha ao atualizar o JSON V2Ray/Xray: " + jsonResult.Message
		}
	}
	if h.cronService != nil {
		_, _ = h.cronService.RemovePendingTestCronjobs(append(usernames, uuids...))
	}
	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}
	c.JSON(status, result)
}

// DeleteUsers deleta usuários (aceita lista de usernames ou UUIDs)
func (h *SSHHandlers) DeleteUsers(c *gin.Context) {
	var payload json.RawMessage
	if err := c.ShouldBindJSON(&payload); err != nil {
		HandleBadRequest(c, "Envie a lista de usuarios a serem deletados")
		return
	}
	var identifiers []string
	if len(payload) > 0 && payload[0] == '{' {
		var request struct {
			UUIDs []string `json:"uuids"`
		}
		if err := json.Unmarshal(payload, &request); err == nil {
			identifiers = request.UUIDs
		}
	} else if err := json.Unmarshal(payload, &identifiers); err != nil {
		HandleBadRequest(c, "Envie a lista de usuarios a serem deletados")
		return
	}

	if len(identifiers) == 0 {
		HandleBadRequest(c, "Envie a lista de usuarios a serem deletados")
		return
	}

	usernames := make([]string, len(identifiers))
	uuids := make([]string, 0, len(identifiers))
	for i, id := range identifiers {
		usernames[i] = h.sshService.ResolveUsername(id)
		if uuid := h.sshService.ResolveUUID(id); uuid != "" {
			uuids = append(uuids, uuid)
		}
	}

	result := h.sshService.DeleteUsers(usernames)
	if h.v2rayService != nil && len(uuids) > 0 && h.v2rayService.HasActiveJSONService() {
		jsonResult := h.v2rayService.DeleteUsers(uuids)
		if jsonResult.Error {
			result.Error = true
			result.Message = "Contas Unix removidas, mas houve falha ao atualizar o JSON V2Ray/Xray: " + jsonResult.Message
		}
	}

	// Remover também do cronjob de testes pendentes caso sejam contas de teste
	if len(usernames) > 0 {
		_, _ = h.cronService.RemovePendingTestCronjobs(usernames)
	}

	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// CreateTestUser cria um ou mais usuários de teste unificados e agenda sua remoção precisa em horas (UTC).
func (h *SSHHandlers) CreateTestUser(c *gin.Context) {
	bodyBytes, err := io.ReadAll(c.Request.Body)
	if err != nil {
		HandleBadRequest(c, "Erro ao ler corpo da requisição")
		return
	}
	trimmed := bytes.TrimSpace(bodyBytes)
	if len(trimmed) == 0 {
		HandleBadRequest(c, "Corpo da requisição vazio")
		return
	}

	var quotaRequests []struct {
		TrafficLimitBytes *int64 `json:"traffic_limit_bytes"`
	}
	quotaJSON := trimmed
	if trimmed[0] != '[' {
		quotaJSON = append(append([]byte{'['}, trimmed...), ']')
	}
	if err := json.Unmarshal(quotaJSON, &quotaRequests); err != nil {
		HandleBadRequest(c, "Dados de usuário teste inválidos: traffic_limit_bytes deve ser um inteiro em bytes")
		return
	}
	var testRequests []models.UserTestRequest
	if trimmed[0] == '[' {
		// Array de testes (legado v2ray ou lote)
		var rawList []map[string]interface{}
		if err := json.Unmarshal(trimmed, &rawList); err != nil {
			HandleBadRequest(c, "Dados de usuário teste inválidos (array esperado)")
			return
		}
		for _, raw := range rawList {
			testRequests = append(testRequests, parseRawTestMap(raw))
		}
	} else {
		// Objeto único
		var raw map[string]interface{}
		if err := json.Unmarshal(trimmed, &raw); err != nil {
			HandleBadRequest(c, "Dados de usuário teste inválidos")
			return
		}
		testRequests = append(testRequests, parseRawTestMap(raw))
	}

	if len(testRequests) == 0 {
		HandleBadRequest(c, "Nenhum usuário teste fornecido")
		return
	}

	// Validar cada requisição de teste
	for i := range testRequests {
		testRequests[i].TrafficLimitBytes = quotaRequests[i].TrafficLimitBytes
		req := testRequests[i]
		if err := req.Validate(); err != nil {
			HandleValidationError(c, "Dados de usuário teste inválidos", []models.ValidationError{
				{
					Field:   "test_user",
					Tag:     "validation",
					Value:   fmt.Sprintf("[%d]", i),
					Message: err.Error(),
				},
			})
			return
		}
	}

	var allDetails []models.UserResponse
	hasError := false

	for _, req := range testRequests {
		res := h.sshService.CreateTestUnifiedUser(req, h.cronService)
		username := req.Username
		if username == "" && len(res.Details) > 0 {
			username = res.Details[0].Username
		}
		if err := h.syncV2RayClients([]models.UserCreateRequest{{Username: username, UUID: req.UUID, ValidateDays: 4, Limit: req.Limit}}, res.Details); err != nil {
			res.Error = true
			res.Message = err.Error()
		}
		if res.Error {
			hasError = true
		}
		allDetails = append(allDetails, res.Details...)
	}

	status := http.StatusOK
	if hasError {
		status = http.StatusBadRequest
	}

	c.JSON(status, models.UserCreateResponse{
		Error:   hasError,
		Message: "Operação de criação de teste concluída",
		Details: allDetails,
		Users:   allDetails,
	})
}

// parseRawTestMap converte um map genérico para models.UserTestRequest com suporte a campos legados
func parseRawTestMap(m map[string]interface{}) models.UserTestRequest {
	var req models.UserTestRequest

	if val, ok := m["username"].(string); ok {
		req.Username = strings.TrimSpace(val)
	}

	if val, ok := m["password"].(string); ok {
		trimmed := strings.TrimSpace(val)
		req.Password = &trimmed
	}

	if val, ok := m["uuid"].(string); ok {
		trimmed := strings.TrimSpace(val)
		req.UUID = &trimmed
	}

	if val, ok := m["limit"].(float64); ok {
		lim := int(val)
		req.Limit = &lim
	}

	// Campo time (horas)
	if val, ok := m["time"].(float64); ok && val > 0 {
		req.Time = int(val)
	} else if expStr, ok := m["expiration_date"].(string); ok && expStr != "" {
		// Converter expiration_date legada (ISO 8601) em horas restantes
		if t, err := time.Parse(time.RFC3339, expStr); err == nil {
			hours := int(time.Until(t).Hours())
			if hours < 1 {
				hours = 1
			} else if hours > 72 {
				hours = 72
			}
			req.Time = hours
		}
	}

	if req.Time <= 0 {
		req.Time = 2 // Padrão 2 horas se não informado
	}

	return req
}

// DisableUser desabilita um usuário (DESCONTINUADO: Rota descontinuada para evitar deleção indevida de usuários)
func (h *SSHHandlers) DisableUser(c *gin.Context) {
	identifier := c.Param("username")
	if identifier == "" {
		identifier = c.Param("identifier")
	}
	if identifier == "" {
		HandleBadRequest(c, "Nome de usuário é obrigatório")
		return
	}
	username := h.sshService.ResolveUsername(identifier)

	result := h.sshService.DisableUser(username)
	c.JSON(http.StatusGone, result)
}

// EnableUser habilita um usuário
func (h *SSHHandlers) EnableUser(c *gin.Context) {
	identifier := c.Param("username")
	if identifier == "" {
		identifier = c.Param("identifier")
	}
	if identifier == "" {
		HandleBadRequest(c, "Nome de usuário é obrigatório")
		return
	}
	username := h.sshService.ResolveUsername(identifier)

	var request models.SSHUserEnableRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		// Se não tiver body, usar nil (sem dias)
		request.Days = nil
	}

	result := h.sshService.EnableUser(username, request.Days)
	if result.Success {
		_, _ = h.cronService.RemovePendingTestCronjobs([]string{identifier, username})
	}

	status := http.StatusOK
	if !result.Success {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// DeleteAllUsers deleta todos os usuários SSH
func (h *SSHHandlers) DeleteAllUsers(c *gin.Context) {
	users, _ := h.sshService.ListUsersWithUUID()
	result := h.sshService.DeleteAllUsers()
	if h.v2rayService != nil && len(users) > 0 && h.v2rayService.HasActiveJSONService() {
		uuids := make([]string, 0, len(users))
		for _, user := range users {
			uuids = append(uuids, user.UUID)
		}
		jsonResult := h.v2rayService.DeleteUsers(uuids)
		if jsonResult.Error {
			result.Error = true
			result.Message = "Contas Unix removidas, mas houve falha ao atualizar o JSON V2Ray/Xray: " + jsonResult.Message
		}
	}

	// Remover todos os cronjobs de usuários de teste pendentes
	if h.cronService != nil {
		_, _ = h.cronService.RemoveAllPendingTestCronjobs()
	}

	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// DeleteExpiredUsers deleta todos os usuários SSH expirados
func (h *SSHHandlers) DeleteExpiredUsers(c *gin.Context) {
	usersWithUUID, _ := h.sshService.ListUsersWithUUID()
	result := h.sshService.DeleteExpiredUsers()
	if h.v2rayService != nil && h.v2rayService.HasActiveJSONService() && len(usersWithUUID) > 0 {
		deletedNames := make(map[string]bool, len(result.Details))
		for _, detail := range result.Details {
			if detail.Success {
				deletedNames[detail.Username] = true
			}
		}
		var uuids []string
		for _, user := range usersWithUUID {
			if deletedNames[user.Username] {
				uuids = append(uuids, user.UUID)
			}
		}
		if len(uuids) > 0 {
			jsonResult := h.v2rayService.DeleteUsers(uuids)
			if jsonResult.Error {
				result.Error = true
				result.Message = "Contas Unix expiradas removidas, mas houve falha ao atualizar o JSON V2Ray/Xray: " + jsonResult.Message
			}
		}
	}

	// Remover eventuais cronjobs pendentes de usuários deletados
	if len(result.Details) > 0 {
		deletedUsernames := make([]string, 0, len(result.Details))
		for _, d := range result.Details {
			if d.Success {
				deletedUsernames = append(deletedUsernames, d.Username)
			}
		}
		if len(deletedUsernames) > 0 {
			_, _ = h.cronService.RemovePendingTestCronjobs(deletedUsernames)
		}
	}

	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}
