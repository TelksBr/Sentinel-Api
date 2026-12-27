package models

import (
	"fmt"
	"time"

	"github.com/go-playground/validator/v10"
)

// Singleton validator — thread-safe, reutilizável
var sshValidate = validator.New()

func init() {
	// Validação de username compatível com POSIX/Linux: letras, números, _, -, .
	_ = sshValidate.RegisterValidation("ssh_username", func(fl validator.FieldLevel) bool {
		username := fl.Field().String()
		if len(username) < 3 || len(username) > 32 {
			return false
		}
		for _, c := range username {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' || c == '.') {
				return false
			}
		}
		return true
	})
}

// SSHUser representa um usuário SSH
type SSHUser struct {
	Username          string `json:"username" validate:"required,min=3,max=32,ssh_username"`
	Password          string `json:"password" validate:"required,min=4"`
	Limit             int    `json:"limit" validate:"min=0"`
	TrafficLimitBytes *int64 `json:"traffic_limit_bytes,omitempty" validate:"omitempty,min=0"`
	ValidateDays      int    `json:"validate" validate:"required,min=1"`
	IsTest            bool   `json:"is_test"`
	Time              int    `json:"time" validate:"min=0"` // Tempo em horas para cronjob
}

// SSHUserResponse representa a resposta de operações SSH (alias para UserResponse)
type SSHUserResponse = UserResponse

// SSHUserCreateResponse representa a resposta de criação de usuários SSH (alias para UserCreateResponse)
type SSHUserCreateResponse = UserCreateResponse

// SSHUserTestRequest representa a requisição de teste SSH
type SSHUserTestRequest struct {
	Username          string  `json:"username" validate:"required,min=3,max=32,ssh_username"`
	Password          string  `json:"password" validate:"required,min=4"`
	UUID              *string `json:"uuid,omitempty"`
	Time              int     `json:"time" validate:"required,min=1,max=72"`
	Limit             int     `json:"limit" validate:"min=0"`
	TrafficLimitBytes *int64  `json:"traffic_limit_bytes,omitempty" validate:"omitempty,min=0"`
}

// SSHUserUpdateRequest representa a requisição de atualização SSH
type SSHUserUpdateRequest struct {
	Password          *string `json:"password,omitempty"`
	ValidateDays      *int    `json:"validate,omitempty" validate:"omitempty,min=1"`
	Limit             *int    `json:"limit,omitempty" validate:"omitempty,min=0"`
	TrafficLimitBytes *int64  `json:"traffic_limit_bytes,omitempty" validate:"omitempty,min=0"`
	UUID              *string `json:"uuid,omitempty"`
}

// SSHUserEnableRequest representa a requisição de habilitação SSH
type SSHUserEnableRequest = UserEnableRequest

// Validate valida a estrutura SSHUser
func (u *SSHUser) Validate() error {
	return sshValidate.Struct(u)
}

// Validate valida a estrutura SSHUserTestRequest
func (r *SSHUserTestRequest) Validate() error {
	return sshValidate.Struct(r)
}

// Validate valida a estrutura SSHUserUpdateRequest
func (r *SSHUserUpdateRequest) Validate() error {
	if r.TrafficLimitBytes != nil && *r.TrafficLimitBytes < 0 {
		return fmt.Errorf("traffic_limit_bytes deve ser maior ou igual a 0")
	}
	// Validar campos se fornecidos
	if r.Password != nil && *r.Password != "" {
		if len(*r.Password) < 4 {
			return fmt.Errorf("a senha deve ter no mínimo 4 caracteres")
		}
	}
	if r.ValidateDays != nil && *r.ValidateDays < 1 {
		return fmt.Errorf("os dias de validade devem ser no mínimo 1")
	}
	if r.Limit != nil && *r.Limit < 0 {
		return fmt.Errorf("o limite deve ser maior ou igual a 0")
	}
	return nil
}

// Validate valida a estrutura SSHUserEnableRequest
func (r *SSHUserEnableRequest) Validate() error {
	return sshValidate.Struct(r)
}

// GetExpirationDate calcula a data de expiração baseada nos dias de validade em UTC
func (u *SSHUser) GetExpirationDate() time.Time {
	return time.Now().UTC().AddDate(0, 0, u.ValidateDays)
}

// GetTestExpirationDate calcula a data de expiração para usuários de teste em UTC
func (u *SSHUser) GetTestExpirationDate() time.Time {
	return time.Now().UTC().Add(time.Duration(u.Time) * time.Hour)
}

// IsReservedUsername verifica se o username está na lista de reservados
func (u *SSHUser) IsReservedUsername() bool {
	reserved := []string{"root", "admin", "sshd", "www-data", "postgres", "mysql", "nginx", "apache"}
	username := u.Username

	for _, reservedName := range reserved {
		if username == reservedName {
			return true
		}
	}
	return false
}
