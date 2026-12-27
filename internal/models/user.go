package models

import (
	"fmt"
	"strings"
	"time"
)

// UserType representa o perfil derivado da conta
type UserType string

const (
	UserTypeSSH    UserType = "ssh"
	UserTypeV2Ray  UserType = "v2ray"
	UserTypeHybrid UserType = "hybrid"
)

// UserCreateRequest representa a requisição unificada de criação de usuário.
// Pode criar usuários SSH-only, V2Ray-only ou híbridos (SSH + V2Ray).
type UserCreateRequest struct {
	Username          string  `json:"username" validate:"required,min=3,max=32,ssh_username"`
	Password          *string `json:"password,omitempty"`
	UUID              *string `json:"uuid,omitempty"`
	Limit             *int    `json:"limit,omitempty"`
	TrafficLimitBytes *int64  `json:"traffic_limit_bytes,omitempty" validate:"omitempty,min=0"`
	ValidateDays      int     `json:"validate" validate:"required,min=1"`
	IsTest            bool    `json:"is_test,omitempty"`
	Time              *int    `json:"time,omitempty"` // Tempo em horas para usuário de teste
}

// UserUpdateRequest representa a requisição unificada de atualização (PUT /user/:username).
type UserUpdateRequest struct {
	Password          *string `json:"password,omitempty"`
	ValidateDays      *int    `json:"validate,omitempty"`
	Limit             *int    `json:"limit,omitempty"`
	TrafficLimitBytes *int64  `json:"traffic_limit_bytes,omitempty" validate:"omitempty,min=0"`
	UUID              *string `json:"uuid,omitempty"`
}

// UserTestRequest representa a requisição de criação de usuário de teste unificado.
type UserTestRequest struct {
	Username          string  `json:"username" validate:"omitempty,min=3,max=32,ssh_username"`
	Password          *string `json:"password,omitempty"`
	UUID              *string `json:"uuid,omitempty"`
	Time              int     `json:"time" validate:"required,min=1,max=72"`
	Limit             *int    `json:"limit,omitempty"`
	TrafficLimitBytes *int64  `json:"traffic_limit_bytes,omitempty" validate:"omitempty,min=0"`
}

// UserEnableRequest representa a requisição de habilitação de um usuário.
type UserEnableRequest struct {
	Days *int `json:"days,omitempty" validate:"omitempty,min=1"`
}

// UserResponse representa a resposta padrão para operações em um usuário.
type UserResponse struct {
	Username string `json:"username"`
	UUID     string `json:"uuid,omitempty"`
	Success  bool   `json:"success"`
	Message  string `json:"message"`
}

// UserCreateResponse representa a resposta agregada para operações de criação ou exclusão em lote.
type UserCreateResponse struct {
	Error        bool           `json:"error"`
	Message      string         `json:"message"`
	Details      []UserResponse `json:"details"`
	Users        []UserResponse `json:"users,omitempty"`
	TotalBefore  int            `json:"total_before,omitempty"`
	TotalDeleted int            `json:"total_deleted,omitempty"`
	TotalAfter   int            `json:"total_after,omitempty"`
	NotDeleted   []UserResponse `json:"not_deleted,omitempty"`
}

// GetUserType identifica o perfil da conta baseado na presença de Password e UUID.
func (u *UserCreateRequest) GetUserType() UserType {
	hasPass := u.Password != nil && strings.TrimSpace(*u.Password) != ""
	hasUUID := u.UUID != nil && strings.TrimSpace(*u.UUID) != ""

	if hasPass && hasUUID {
		return UserTypeHybrid
	}
	if hasUUID {
		return UserTypeV2Ray
	}
	return UserTypeSSH
}

// Validate valida a estrutura UserCreateRequest e suas regras de negócio.
func (u *UserCreateRequest) Validate() error {
	if err := sshValidate.Struct(u); err != nil {
		return err
	}

	hasPass := u.Password != nil && strings.TrimSpace(*u.Password) != ""
	hasUUID := u.UUID != nil && strings.TrimSpace(*u.UUID) != ""

	if !hasPass && !hasUUID {
		return fmt.Errorf("o usuário deve possuir senha (SSH), UUID (V2Ray) ou ambos (Híbrido)")
	}

	if hasPass && len(*u.Password) < 4 {
		return fmt.Errorf("a senha deve ter no mínimo 4 caracteres")
	}

	if hasUUID && !isValidUUID(*u.UUID) {
		return fmt.Errorf("o uuid fornecido é inválido")
	}

	if u.Limit != nil && *u.Limit < 0 {
		return fmt.Errorf("o limite deve ser maior ou igual a 0")
	}

	return nil
}

// Validate valida a estrutura UserUpdateRequest.
func (r *UserUpdateRequest) Validate() error {
	hasAny := false

	if r.Password != nil {
		hasAny = true
		if *r.Password != "" && len(*r.Password) < 4 {
			return fmt.Errorf("a senha deve ter no mínimo 4 caracteres")
		}
	}

	if r.ValidateDays != nil {
		hasAny = true
		if *r.ValidateDays < 1 {
			return fmt.Errorf("os dias de validade devem ser no mínimo 1")
		}
	}

	if r.Limit != nil {
		hasAny = true
		if *r.Limit < 0 {
			return fmt.Errorf("o limite deve ser maior ou igual a 0")
		}
	}

	if r.TrafficLimitBytes != nil {
		hasAny = true
		if *r.TrafficLimitBytes < 0 {
			return fmt.Errorf("traffic_limit_bytes deve ser maior ou igual a 0")
		}
	}

	if r.UUID != nil {
		hasAny = true
		if *r.UUID != "" && !isValidUUID(*r.UUID) {
			return fmt.Errorf("o uuid fornecido é inválido")
		}
	}

	if !hasAny {
		return fmt.Errorf("nenhum parâmetro de atualização válido fornecido")
	}

	return nil
}

// Validate valida a estrutura UserTestRequest.
func (r *UserTestRequest) Validate() error {
	hasPass := r.Password != nil && strings.TrimSpace(*r.Password) != ""
	hasUUID := r.UUID != nil && strings.TrimSpace(*r.UUID) != ""

	// Se não tem username nem UUID
	if strings.TrimSpace(r.Username) == "" && !hasUUID {
		return fmt.Errorf("o nome de usuário ou uuid deve ser fornecido para o teste")
	}

	// Se username foi fornecido, validar com sshValidate
	if strings.TrimSpace(r.Username) != "" {
		if err := sshValidate.Struct(r); err != nil {
			return err
		}
	} else {
		// Validar Time
		if r.Time < 1 || r.Time > 72 {
			return fmt.Errorf("o campo time deve estar entre 1 e 72 horas")
		}
	}

	if !hasPass && !hasUUID {
		return fmt.Errorf("o usuário de teste deve possuir senha (SSH), UUID (V2Ray) ou ambos (Híbrido)")
	}

	if hasPass && len(*r.Password) < 4 {
		return fmt.Errorf("a senha deve ter no mínimo 4 caracteres")
	}

	if hasUUID && !isValidUUID(*r.UUID) {
		return fmt.Errorf("o uuid fornecido é inválido")
	}

	if r.Limit != nil && *r.Limit < 0 {
		return fmt.Errorf("o limite deve ser maior ou igual a 0")
	}

	if r.TrafficLimitBytes != nil && *r.TrafficLimitBytes < 0 {
		return fmt.Errorf("traffic_limit_bytes deve ser maior ou igual a 0")
	}
	return nil
}

// GetTestExpirationDate calcula a data de expiração para o teste
func (r *UserTestRequest) GetTestExpirationDate() time.Time {
	return time.Now().UTC().Add(time.Duration(r.Time) * time.Hour)
}

// GetUserType identifica o tipo do usuário de teste
func (r *UserTestRequest) GetUserType() UserType {
	hasPass := r.Password != nil && strings.TrimSpace(*r.Password) != ""
	hasUUID := r.UUID != nil && strings.TrimSpace(*r.UUID) != ""

	if hasPass && hasUUID {
		return UserTypeHybrid
	}
	if hasUUID {
		return UserTypeV2Ray
	}
	return UserTypeSSH
}

// isValidUUID verifica se a string é um UUID válido no formato 8-4-4-4-12
func isValidUUID(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 36 {
		return false
	}
	for i := 0; i < 36; i++ {
		c := s[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}
