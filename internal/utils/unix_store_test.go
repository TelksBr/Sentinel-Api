package utils

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func createMockUnixEnv(t *testing.T) (string, func()) {
	t.Helper()
	tempDir, err := os.MkdirTemp("", "unix_store_test_*")
	if err != nil {
		t.Fatalf("Erro ao criar temp dir: %v", err)
	}

	initialPasswd := `root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
sshd:x:105:65534::/run/sshd:/usr/sbin/nologin
existinguser:x:1001:1001::/nonexistent:/bin/false
`
	initialShadow := `root:$6$salt$hash:19800:0:99999:7:::
daemon:*:19800:0:99999:7:::
sshd:*:19800:0:99999:7:::
existinguser:$6$salt$userhash:19800:0:99999:7::19850:
`
	initialGroup := `root:x:0:
daemon:x:1:
nogroup:x:65534:
existinguser:x:1001:
`
	initialGShadow := `root:*::
daemon:*::
nogroup:*::
existinguser:!::
`
	_ = os.WriteFile(filepath.Join(tempDir, "passwd"), []byte(initialPasswd), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "shadow"), []byte(initialShadow), 0640)
	_ = os.WriteFile(filepath.Join(tempDir, "group"), []byte(initialGroup), 0644)
	_ = os.WriteFile(filepath.Join(tempDir, "gshadow"), []byte(initialGShadow), 0640)

	cleanup := func() {
		_ = os.RemoveAll(tempDir)
	}
	return tempDir, cleanup
}

func TestUnixStore_LoadAndSave(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	if len(store.Passwd) != 4 {
		t.Errorf("Esperava 4 entradas no passwd, obteve %d", len(store.Passwd))
	}
	if len(store.Shadow) != 4 {
		t.Errorf("Esperava 4 entradas no shadow, obteve %d", len(store.Shadow))
	}

	// Adicionar um novo usuário
	hash, _ := Sha512Crypt("senha123", "salt1234", 5000)
	isNew := store.UpsertUser("novousuario", hash, 0, 0, DaysToShadowExpireDays(30), "/bin/false", 2)
	if !isNew {
		t.Errorf("Esperava que novousuario fosse novo")
	}

	if limit, exists := store.GetUserLimit("novousuario"); !exists || limit != 2 {
		t.Errorf("Esperava limite 2 para novousuario, obteve %d (exists=%v)", limit, exists)
	}

	if err := store.Save(); err != nil {
		t.Fatalf("Erro ao salvar store: %v", err)
	}

	// Recarregar e verificar persistência
	store2 := NewUnixStore(tempDir)
	if err := store2.Load(); err != nil {
		t.Fatalf("Erro ao recarregar store: %v", err)
	}

	if len(store2.Passwd) != 5 {
		t.Errorf("Esperava 5 entradas no passwd após salvar, obteve %d", len(store2.Passwd))
	}

	idx, ok := store2.passwdMap["novousuario"]
	if !ok {
		t.Fatalf("novousuario não encontrado no map")
	}

	if store2.Passwd[idx].UID != 1000 && store2.Passwd[idx].UID != 1002 {
		t.Errorf("UID atribuído inesperado: %d", store2.Passwd[idx].UID)
	}
}

func TestUnixStore_SystemUserProtection(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	if !store.IsSystemUser("root") {
		t.Errorf("root deveria ser considerado system user")
	}
	if !store.IsSystemUser("sshd") {
		t.Errorf("sshd deveria ser considerado system user")
	}
	if store.IsSystemUser("existinguser") {
		t.Errorf("existinguser (UID 1001) não deveria ser system user")
	}

	// Tentar deletar root
	_, _, err := store.DeleteUser("root")
	if err == nil {
		t.Errorf("Deveria ter retornado erro ao tentar deletar root")
	}
}

func TestUnixStore_DeleteBatch(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	// Adicionar mais usuários
	store.UpsertUser("user1", "$6$hash1", 2001, 2001, "19900", "/bin/false", 0)
	store.UpsertUser("user2", "$6$hash2", 2002, 2002, "19900", "/bin/false", 0)
	store.UpsertUser("user3", "$6$hash3", 2003, 2003, "19900", "/bin/false", 0)
	_ = store.Save()

	deletedUIDs, notFound, sysUsers := store.DeleteUsers([]string{"user1", "user3", "root", "naoexiste"})

	if len(deletedUIDs) != 2 {
		t.Errorf("Esperava 2 UIDs deletados, obteve %d (%v)", len(deletedUIDs), deletedUIDs)
	}
	if len(notFound) != 1 || notFound[0] != "naoexiste" {
		t.Errorf("Esperava 'naoexiste' em notFound, obteve %v", notFound)
	}
	if len(sysUsers) != 1 || sysUsers[0] != "root" {
		t.Errorf("Esperava 'root' em sysUsers, obteve %v", sysUsers)
	}

	_ = store.Save()

	// Recarregar e checar
	store2 := NewUnixStore(tempDir)
	_ = store2.Load()
	if _, ok := store2.passwdMap["user1"]; ok {
		t.Errorf("user1 ainda existe no passwd")
	}
	if _, ok := store2.passwdMap["user2"]; !ok {
		t.Errorf("user2 deveria ter sido mantido")
	}
	if _, ok := store2.passwdMap["user3"]; ok {
		t.Errorf("user3 ainda existe no passwd")
	}
}

func TestUnixStore_DisableAndEnable(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	_ = store.Load()

	// Desabilitar existinguser
	uid, err := store.SetUserDisabled("existinguser")
	if err != nil {
		t.Fatalf("Erro ao desabilitar usuário: %v", err)
	}
	if uid != 1001 {
		t.Errorf("UID incorreto retornado: %d", uid)
	}

	pIdx := store.passwdMap["existinguser"]
	sIdx := store.shadowMap["existinguser"]

	if store.Passwd[pIdx].Shell != "/usr/sbin/nologin" {
		t.Errorf("Shell deveria ser nologin, obteve %s", store.Passwd[pIdx].Shell)
	}
	if !strings.HasPrefix(store.Shadow[sIdx].PasswordHash, "!") {
		t.Errorf("Password hash deveria ter prefixo !, obteve %s", store.Shadow[sIdx].PasswordHash)
	}

	// Reabilitar existinguser
	newExpire := DaysToShadowExpireDays(30)
	err = store.SetUserEnabled("existinguser", newExpire)
	if err != nil {
		t.Fatalf("Erro ao reabilitar usuário: %v", err)
	}

	if store.Passwd[pIdx].Shell != "/bin/false" {
		t.Errorf("Shell deveria ser /bin/false, obteve %s", store.Passwd[pIdx].Shell)
	}
	if strings.HasPrefix(store.Shadow[sIdx].PasswordHash, "!") {
		t.Errorf("Password hash não deveria ter prefixo !, obteve %s", store.Shadow[sIdx].PasswordHash)
	}
	if store.Shadow[sIdx].ExpireDays != newExpire {
		t.Errorf("Data de expiração incorreta: %s vs %s", store.Shadow[sIdx].ExpireDays, newExpire)
	}
}

func TestUnixStore_CountSSHUsers(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	// Mock inicial tem 1 usuário não-sistema (existinguser com /bin/false)
	if count := store.CountSSHUsers(); count != 1 {
		t.Errorf("Esperava 1 usuário SSH, obteve %d", count)
	}

	if count := CountTotalSSHUsers(tempDir); count != 1 {
		t.Errorf("CountTotalSSHUsers esperava 1, obteve %d", count)
	}

	// Adicionar 5 novos usuários SSH
	for i := 1; i <= 5; i++ {
		store.UpsertUser(fmt.Sprintf("user%d", i), "$6$hash", 2000+i, 2000+i, "19900", "/bin/false", 0)
	}
	// Adicionar 1 usuário admin com /bin/bash (não deve contar como túnel SSH)
	store.UpsertUser("admin_bash", "$6$hash", 3000, 3000, "", "/bin/bash", 0)
	_ = store.Save()

	if count := store.CountSSHUsers(); count != 6 {
		t.Errorf("Esperava 6 usuários SSH no store, obteve %d", count)
	}

	if count := CountTotalSSHUsers(tempDir); count != 6 {
		t.Errorf("CountTotalSSHUsers esperava 6 usuários SSH, obteve %d", count)
	}
}

func TestUnixStore_CountExpiredSSHUsers(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	// existinguser no mock tem ExpireDays: "19850" (no passado) -> expirado = 1
	if count := store.CountExpiredSSHUsers(); count != 1 {
		t.Errorf("Esperava 1 usuário expirado, obteve %d", count)
	}
	if count := CountTotalExpiredSSHUsers(tempDir); count != 1 {
		t.Errorf("CountTotalExpiredSSHUsers esperava 1, obteve %d", count)
	}

	// Adicionar 1 expirado, 1 válido, 1 sem expiração, 1 expirado com bash
	store.UpsertUser("exp1", "$6$hash", 2001, 2001, "1000", "/bin/false", 0)
	store.UpsertUser("val1", "$6$hash", 2002, 2002, DaysToShadowExpireDays(30), "/bin/false", 0)
	store.UpsertUser("no_exp", "$6$hash", 2003, 2003, "", "/bin/false", 0)
	store.UpsertUser("exp_bash", "$6$hash", 2004, 2004, "1000", "/bin/bash", 0)
	_ = store.Save()

	// existinguser + exp1 = 2 expirados
	if count := store.CountExpiredSSHUsers(); count != 2 {
		t.Errorf("Esperava 2 usuários SSH expirados no store, obteve %d", count)
	}
	if count := CountTotalExpiredSSHUsers(tempDir); count != 2 {
		t.Errorf("CountTotalExpiredSSHUsers esperava 2, obteve %d", count)
	}
}

func TestUnixStore_DeleteExpiredUsers(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	// existinguser no mock tem ExpireDays: "19850" (no passado)
	// Vamos adicionar:
	// - expired1 (expirado: 1000 dias atrás)
	// - valid1 (válido: 30 dias no futuro)
	// - no_expire (sem data de expiração: "")
	// - expired_bash (expirado mas com shell /bin/bash -> não deve ser deletado)
	store.UpsertUser("expired1", "$6$hash", 2001, 2001, "1000", "/bin/false", 0)
	store.UpsertUser("valid1", "$6$hash", 2002, 2002, DaysToShadowExpireDays(30), "/bin/false", 0)
	store.UpsertUser("no_expire", "$6$hash", 2003, 2003, "", "/bin/false", 0)
	store.UpsertUser("expired_bash", "$6$hash", 2004, 2004, "1000", "/bin/bash", 0)
	_ = store.Save()

	deletedUsernames, deletedUIDs, totalDeleted := store.DeleteExpiredUsers()

	// existinguser (19850 < hoje) e expired1 (1000 < hoje) devem ser deletados
	if totalDeleted != 2 {
		t.Errorf("Esperava 2 usuários deletados, obteve %d (%v)", totalDeleted, deletedUsernames)
	}

	if len(deletedUIDs) != 2 {
		t.Errorf("Esperava 2 UIDs deletados, obteve %d", len(deletedUIDs))
	}

	_ = store.Save()

	// Recarregar do disco e verificar
	store2 := NewUnixStore(tempDir)
	if err := store2.Load(); err != nil {
		t.Fatalf("Erro ao recarregar store: %v", err)
	}

	for _, username := range []string{"existinguser", "expired1"} {
		if _, exists := store2.passwdMap[username]; exists {
			t.Errorf("Usuário expirado %s ainda existe no passwd", username)
		}
		if _, exists := store2.shadowMap[username]; exists {
			t.Errorf("Usuário expirado %s ainda existe no shadow", username)
		}
	}

	for _, username := range []string{"root", "daemon", "sshd", "valid1", "no_expire", "expired_bash"} {
		if _, exists := store2.passwdMap[username]; !exists {
			t.Errorf("Usuário %s deveria ter sido preservado no passwd", username)
		}
	}
}

func TestUnixStore_GECOSLimit(t *testing.T) {
	// 1. Testar helpers de formatação e parsing
	if s := FormatLimitGECOS(2); s != "limit=2" {
		t.Errorf("FormatLimitGECOS(2) = %s, esperava limit=2", s)
	}
	if s := FormatLimitGECOS(0); s != "limit=0" {
		t.Errorf("FormatLimitGECOS(0) = %s, esperava limit=0", s)
	}
	if s := FormatLimitGECOS(-1); s != "limit=0" {
		t.Errorf("FormatLimitGECOS(-1) = %s, esperava limit=0", s)
	}

	if n := ParseLimitGECOS("limit=2"); n != 2 {
		t.Errorf("ParseLimitGECOS('limit=2') = %d, esperava 2", n)
	}
	if n := ParseLimitGECOS("2"); n != 2 {
		t.Errorf("ParseLimitGECOS('2') = %d, esperava 2", n)
	}
	if n := ParseLimitGECOS("Nome,limit=5,1234"); n != 5 {
		t.Errorf("ParseLimitGECOS('Nome,limit=5,1234') = %d, esperava 5", n)
	}
	if n := ParseLimitGECOS(""); n != 0 {
		t.Errorf("ParseLimitGECOS('') = %d, esperava 0", n)
	}
	if n := ParseLimitGECOS("invalido"); n != 0 {
		t.Errorf("ParseLimitGECOS('invalido') = %d, esperava 0", n)
	}

	// 2. Testar persistência em arquivo
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	// Criar usuário com limit 3
	store.UpsertUser("user_limit", "$6$hash", 2050, 2050, "19900", "/bin/false", 3)
	if err := store.Save(); err != nil {
		t.Fatalf("Erro ao salvar store: %v", err)
	}

	// Recarregar do disco e verificar se persistiu no /etc/passwd
	storeReloaded := NewUnixStore(tempDir)
	if err := storeReloaded.Load(); err != nil {
		t.Fatalf("Erro ao recarregar store: %v", err)
	}

	limit, exists := storeReloaded.GetUserLimit("user_limit")
	if !exists {
		t.Fatalf("user_limit não encontrado após reload")
	}
	if limit != 3 {
		t.Errorf("Esperava limite 3, obteve %d", limit)
	}

	// Testar UpdateUserLimit
	updated := storeReloaded.UpdateUserLimit("user_limit", 10)
	if !updated {
		t.Errorf("UpdateUserLimit retornou false para usuário existente")
	}
	_ = storeReloaded.Save()

	storeReloaded2 := NewUnixStore(tempDir)
	_ = storeReloaded2.Load()
	limit2, _ := storeReloaded2.GetUserLimit("user_limit")
	if limit2 != 10 {
		t.Errorf("Esperava limite 10 após update, obteve %d", limit2)
	}

	// Testar UpdateUserLimit em usuário inexistente
	if updatedNonExistent := storeReloaded2.UpdateUserLimit("nao_existe", 5); updatedNonExistent {
		t.Errorf("UpdateUserLimit deveria retornar false para usuário inexistente")
	}
}

func TestUnixStore_GECOSWithUUID(t *testing.T) {
	uuid1 := "550e8400-e29b-41d4-a716-446655440000"

	// 1. FormatUserGECOS
	if s := FormatUserGECOS(uuid1, 2); s != "uuid="+uuid1+",limit=2" {
		t.Errorf("FormatUserGECOS com limit=2 = %s, esperava uuid=%s,limit=2", s, uuid1)
	}
	if s := FormatUserGECOS(uuid1, 0); s != "uuid="+uuid1 {
		t.Errorf("FormatUserGECOS com limit=0 = %s, esperava uuid=%s", s, uuid1)
	}
	if s := FormatUserGECOS("", 3); s != "limit=3" {
		t.Errorf("FormatUserGECOS sem uuid e limit=3 = %s, esperava limit=3", s)
	}
	if s := FormatUserGECOS("", 0); s != "limit=0" {
		t.Errorf("FormatUserGECOS sem uuid e limit=0 = %s, esperava limit=0", s)
	}

	// 2. ParseUUIDGECOS e ParseUserGECOS
	parsedUUID := ParseUUIDGECOS(uuid1 + ",limit=2")
	if parsedUUID != uuid1 {
		t.Errorf("ParseUUIDGECOS = %s, esperava %s", parsedUUID, uuid1)
	}
	parsedUUID2 := ParseUUIDGECOS(uuid1)
	if parsedUUID2 != uuid1 {
		t.Errorf("ParseUUIDGECOS puro = %s, esperava %s", parsedUUID2, uuid1)
	}
	parsedUUID3 := ParseUUIDGECOS("limit=2")
	if parsedUUID3 != "" {
		t.Errorf("ParseUUIDGECOS sem uuid deveria ser vazio, obteve %s", parsedUUID3)
	}

	u, lim := ParseUserGECOS(uuid1 + ",limit=5")
	if u != uuid1 || lim != 5 {
		t.Errorf("ParseUserGECOS obteve u=%s, lim=%d, esperava %s e 5", u, lim, uuid1)
	}
}

func TestUnixStore_V2RayOnlyAndHybrid(t *testing.T) {
	tempDir, cleanup := createMockUnixEnv(t)
	defer cleanup()

	store := NewUnixStore(tempDir)
	if err := store.Load(); err != nil {
		t.Fatalf("Erro ao carregar store: %v", err)
	}

	uuidV2 := "550e8400-e29b-41d4-a716-446655440001"
	uuidHybrid := "550e8400-e29b-41d4-a716-446655440002"

	// 1. Criar usuário V2Ray-only (sem senha, shell /usr/sbin/nologin)
	store.UpsertUser("v2_user", "", 0, 0, DaysToShadowExpireDays(30), "/usr/sbin/nologin", 0, uuidV2)

	// 2. Criar usuário Híbrido (com senha hash, shell /bin/false, limit 3)
	store.UpsertUser("hybrid_user", "$6$hash", 0, 0, DaysToShadowExpireDays(30), "/bin/false", 3, uuidHybrid)

	if err := store.Save(); err != nil {
		t.Fatalf("Erro ao salvar store: %v", err)
	}

	// Recarregar e validar persistência
	reloaded := NewUnixStore(tempDir)
	if err := reloaded.Load(); err != nil {
		t.Fatalf("Erro ao recarregar store: %v", err)
	}

	// Validar V2Ray-only
	pIdxV2, existsV2 := reloaded.passwdMap["v2_user"]
	if !existsV2 {
		t.Fatalf("v2_user não encontrado no passwdMap")
	}
	pEntryV2 := reloaded.Passwd[pIdxV2]
	if pEntryV2.Shell != "/usr/sbin/nologin" {
		t.Errorf("Esperava shell /usr/sbin/nologin, obteve %s", pEntryV2.Shell)
	}
	if pEntryV2.GECOS != "uuid="+uuidV2 {
		t.Errorf("Esperava GECOS uuid=%s, obteve %s", uuidV2, pEntryV2.GECOS)
	}
	sIdxV2, _ := reloaded.shadowMap["v2_user"]
	if reloaded.Shadow[sIdxV2].PasswordHash != "!" {
		t.Errorf("Esperava hash '!' no shadow para V2Ray-only, obteve %s", reloaded.Shadow[sIdxV2].PasswordHash)
	}

	// Validar FindUserByUUID
	foundUser, found := reloaded.FindUserByUUID(uuidV2)
	if !found || foundUser != "v2_user" {
		t.Errorf("FindUserByUUID(%s) = (%s, %v), esperava (v2_user, true)", uuidV2, foundUser, found)
	}

	foundUserHybrid, foundHybrid := reloaded.FindUserByUUID(uuidHybrid)
	if !foundHybrid || foundUserHybrid != "hybrid_user" {
		t.Errorf("FindUserByUUID(%s) = (%s, %v), esperava (hybrid_user, true)", uuidHybrid, foundUserHybrid, foundHybrid)
	}

	// Testar UpdateUserLimit preservando UUID
	reloaded.UpdateUserLimit("hybrid_user", 10)
	pIdxHybrid, _ := reloaded.passwdMap["hybrid_user"]
	if reloaded.Passwd[pIdxHybrid].GECOS != "uuid="+uuidHybrid+",limit=10" {
		t.Errorf("UpdateUserLimit destruiu o UUID! GECOS atual: %s", reloaded.Passwd[pIdxHybrid].GECOS)
	}

	// Testar UpdateUserUUID preservando Limit
	newUUID := "550e8400-e29b-41d4-a716-446655440003"
	reloaded.UpdateUserUUID("hybrid_user", newUUID)
	if reloaded.Passwd[pIdxHybrid].GECOS != "uuid="+newUUID+",limit=10" {
		t.Errorf("UpdateUserUUID destruiu o Limit! GECOS atual: %s", reloaded.Passwd[pIdxHybrid].GECOS)
	}
}



