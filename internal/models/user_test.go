package models

import (
	"testing"
)

func TestUserCreateRequest_ValidationAndTypes(t *testing.T) {
	validUUID := "550e8400-e29b-41d4-a716-446655440000"
	invalidUUID := "not-a-uuid"
	validPass := "minhasenha123"
	shortPass := "12"

	// 1. SSH-only
	sshReq := UserCreateRequest{
		Username:     "user_ssh",
		Password:     &validPass,
		ValidateDays: 30,
	}
	if err := sshReq.Validate(); err != nil {
		t.Errorf("SSH request deveria ser válida, erro: %v", err)
	}
	if sshReq.GetUserType() != UserTypeSSH {
		t.Errorf("Esperava UserTypeSSH, obteve %v", sshReq.GetUserType())
	}

	// 2. V2Ray-only
	v2Req := UserCreateRequest{
		Username:     "user_v2",
		UUID:         &validUUID,
		ValidateDays: 30,
	}
	if err := v2Req.Validate(); err != nil {
		t.Errorf("V2Ray-only request deveria ser válida, erro: %v", err)
	}
	if v2Req.GetUserType() != UserTypeV2Ray {
		t.Errorf("Esperava UserTypeV2Ray, obteve %v", v2Req.GetUserType())
	}

	// 3. Híbrido (SSH + V2Ray)
	hybridReq := UserCreateRequest{
		Username:     "user_hybrid",
		Password:     &validPass,
		UUID:         &validUUID,
		ValidateDays: 30,
	}
	if err := hybridReq.Validate(); err != nil {
		t.Errorf("Hybrid request deveria ser válida, erro: %v", err)
	}
	if hybridReq.GetUserType() != UserTypeHybrid {
		t.Errorf("Esperava UserTypeHybrid, obteve %v", hybridReq.GetUserType())
	}

	// 4. Sem senha e sem UUID (deve falhar)
	emptyAuthReq := UserCreateRequest{
		Username:     "user_empty",
		ValidateDays: 30,
	}
	if err := emptyAuthReq.Validate(); err == nil {
		t.Errorf("Deveria falhar se não tiver nem senha nem UUID")
	}

	// 5. Senha curta
	shortPassReq := UserCreateRequest{
		Username:     "user_short",
		Password:     &shortPass,
		ValidateDays: 30,
	}
	if err := shortPassReq.Validate(); err == nil {
		t.Errorf("Deveria falhar para senha < 4 caracteres")
	}

	// 6. UUID inválido
	invalidUUIDReq := UserCreateRequest{
		Username:     "user_inv_uuid",
		UUID:         &invalidUUID,
		ValidateDays: 30,
	}
	if err := invalidUUIDReq.Validate(); err == nil {
		t.Errorf("Deveria falhar para UUID inválido")
	}

	// 7. Limite negativo
	negativeLimit := -1
	negLimitReq := UserCreateRequest{
		Username:     "user_neg_limit",
		Password:     &validPass,
		Limit:        &negativeLimit,
		ValidateDays: 30,
	}
	if err := negLimitReq.Validate(); err == nil {
		t.Errorf("Deveria falhar para limit < 0")
	}
}

func TestUserUpdateRequest_Validate(t *testing.T) {
	// 1. Vazio (deve falhar)
	emptyReq := UserUpdateRequest{}
	if err := emptyReq.Validate(); err == nil {
		t.Errorf("Deveria falhar quando nenhum campo for fornecido")
	}

	// 2. Apenas limit
	limit := 5
	limReq := UserUpdateRequest{Limit: &limit}
	if err := limReq.Validate(); err != nil {
		t.Errorf("Apenas limit deveria ser válido: %v", err)
	}

	// 3. Apenas validade
	validade := 45
	valReq := UserUpdateRequest{ValidateDays: &validade}
	if err := valReq.Validate(); err != nil {
		t.Errorf("Apenas validade deveria ser válido: %v", err)
	}

	// 4. Apenas UUID
	validUUID := "550e8400-e29b-41d4-a716-446655440000"
	uuidReq := UserUpdateRequest{UUID: &validUUID}
	if err := uuidReq.Validate(); err != nil {
		t.Errorf("Apenas UUID deveria ser válido: %v", err)
	}

	// 5. UUID inválido
	invUUID := "invalido"
	invUUIDReq := UserUpdateRequest{UUID: &invUUID}
	if err := invUUIDReq.Validate(); err == nil {
		t.Errorf("Deveria falhar para UUID inválido")
	}
}
