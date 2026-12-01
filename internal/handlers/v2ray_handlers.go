package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"api-v2/internal/cron"
	"api-v2/internal/models"
	"api-v2/internal/services"

	"github.com/gin-gonic/gin"
)

// V2RayHandlers implementa os handlers V2Ray
type V2RayHandlers struct {
	v2rayService *services.V2RayService
	cronService  *cron.CronjobService
}

// NewV2RayHandlers cria uma nova instância dos handlers V2Ray
func NewV2RayHandlers(v2rayService *services.V2RayService, cronService *cron.CronjobService) *V2RayHandlers {
	return &V2RayHandlers{
		v2rayService: v2rayService,
		cronService:  cronService,
	}
}

// CreateUsers cria usuários V2Ray
func (h *V2RayHandlers) CreateUsers(c *gin.Context) {
	var users []models.V2RayUser
	if err := c.ShouldBindJSON(&users); err != nil {
		HandleBadRequest(c, "Envie uma lista válida.")
		return
	}

	// Validar cada usuário
	for i, user := range users {
		if err := user.Validate(); err != nil {
			HandleValidationError(c, "Dados de usuário V2Ray inválidos", []models.ValidationError{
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

	result := h.v2rayService.CreateUsers(users)
	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// DeleteUsers deleta usuários V2Ray
func (h *V2RayHandlers) DeleteUsers(c *gin.Context) {
	var request models.V2RayUserDeleteRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		HandleBadRequest(c, "Informe um UUID.")
		return
	}

	if err := request.Validate(); err != nil {
		HandleValidationError(c, "Dados de deleção inválidos", []models.ValidationError{
			{
				Field:   "uuids",
				Tag:     "validation",
				Value:   "",
				Message: err.Error(),
			},
		})
		return
	}

	result := h.v2rayService.DeleteUsers(request.UUIDs)
	if h.cronService != nil {
		_, _ = h.cronService.RemovePendingTestCronjobs(request.UUIDs)
	}

	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// CreateTestUser cria um usuário de teste V2Ray
func (h *V2RayHandlers) CreateTestUser(c *gin.Context) {
	bodyBytes, err := io.ReadAll(c.Request.Body)
	if err != nil {
		HandleBadRequest(c, "Erro ao ler corpo da requisição")
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewBuffer(bodyBytes))

	var users []models.V2RayUser
	if err := json.Unmarshal(bodyBytes, &users); err != nil {
		var singleUser models.V2RayUser
		if errSingle := json.Unmarshal(bodyBytes, &singleUser); errSingle == nil && singleUser.UUID != "" {
			users = []models.V2RayUser{singleUser}
		} else {
			HandleBadRequest(c, "Envie um objeto ou array de usuários válido.")
			return
		}
	}

	// Validar cada usuário
	for i, user := range users {
		if err := user.Validate(); err != nil {
			HandleValidationError(c, "Dados de usuário V2Ray de teste inválidos", []models.ValidationError{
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

	result := h.v2rayService.CreateUsers(users)

	// Agendar cronjob para cada usuário de teste criado com sucesso
	if !result.Error && h.cronService != nil {
		for _, user := range users {
			hours := 2
			if expTime, err := time.Parse(time.RFC3339, user.ExpirationDate); err == nil {
				rem := time.Until(expTime).Hours()
				if rem > 0 {
					hours = int(math.Ceil(rem))
				}
			}
			_ = h.cronService.AddTestCronjob(user.UUID, "v2ray", hours)
		}
	}

	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// UpdateValidate atualiza a validade de um usuário V2Ray
func (h *V2RayHandlers) UpdateValidate(c *gin.Context) {
	uuid := c.Param("uuid")
	if uuid == "" {
		HandleBadRequest(c, "UUID é obrigatório")
		return
	}

	var request models.V2RayUserUpdateRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		HandleBadRequest(c, "Dados de atualização inválidos")
		return
	}

	if err := request.Validate(); err != nil {
		HandleValidationError(c, "Dados de atualização inválidos", []models.ValidationError{
			{
				Field:   "validate",
				Tag:     "validation",
				Value:   "",
				Message: err.Error(),
			},
		})
		return
	}

	result := h.v2rayService.UpdateValidate(uuid, request.ValidateDays)
	if result.Success && h.cronService != nil {
		_, _ = h.cronService.RemovePendingTestCronjobs([]string{uuid})
	}

	status := http.StatusOK
	if !result.Success {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// DisableUser desabilita um usuário V2Ray
func (h *V2RayHandlers) DisableUser(c *gin.Context) {
	uuid := c.Param("uuid")
	if uuid == "" {
		HandleBadRequest(c, "UUID é obrigatório")
		return
	}

	result := h.v2rayService.DisableUser(uuid)
	status := http.StatusOK
	if !result.Success {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// EnableUser habilita um usuário V2Ray
func (h *V2RayHandlers) EnableUser(c *gin.Context) {
	uuid := c.Param("uuid")
	if uuid == "" {
		HandleBadRequest(c, "UUID é obrigatório")
		return
	}

	var request models.V2RayUserEnableRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		HandleBadRequest(c, "Dados de habilitação inválidos")
		return
	}

	if err := request.Validate(); err != nil {
		HandleValidationError(c, "Dados de habilitação inválidos", []models.ValidationError{
			{
				Field:   "enable",
				Tag:     "validation",
				Value:   "",
				Message: err.Error(),
			},
		})
		return
	}

	result := h.v2rayService.EnableUser(uuid, request.ExpirationDate)
	if result.Success && h.cronService != nil {
		_, _ = h.cronService.RemovePendingTestCronjobs([]string{uuid})
	}

	status := http.StatusOK
	if !result.Success {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

// DeleteAllUsers deleta todos os usuários V2Ray
func (h *V2RayHandlers) DeleteAllUsers(c *gin.Context) {
	result := h.v2rayService.DeleteAllUsers()
	if h.cronService != nil {
		_, _ = h.cronService.RemoveAllPendingTestCronjobs()
	}

	status := http.StatusOK
	if result.Error {
		status = http.StatusBadRequest
	}

	c.JSON(status, result)
}

