package cron

import (
	"api-v2/internal/services"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"
)

const (
	CRONJOB_DIR  = "/root/sentinel/temp"
	CRONJOB_FILE = "/root/sentinel/temp/cronjobs.json"
)

func cronjobFilePath() string {
	if p := strings.TrimSpace(os.Getenv("SENTINEL_CRONJOBS_FILE")); p != "" {
		return p
	}
	altFile := "/root/sentinel/temp/cronjob.json"
	if _, err := os.Stat(altFile); err == nil {
		return altFile
	}
	return CRONJOB_FILE
}

func cronjobDirPath() string {
	return filepath.Dir(cronjobFilePath())
}

// CronjobService gerencia os cronjobs da aplicação
type CronjobService struct {
	cron         *cron.Cron
	sshService   *services.SSHService
	v2rayService *services.V2RayService
	fileMutex    sync.Mutex // protege leitura/escrita do arquivo cronjobs.json
}

// lockCronjobStore bloqueia via mutex em memória
func (cs *CronjobService) lockCronjobStore() (unlock func(), err error) {
	cs.fileMutex.Lock()
	return func() {
		cs.fileMutex.Unlock()
	}, nil
}

// NewCronjobService cria uma nova instância do serviço de cronjobs
func NewCronjobService(sshService *services.SSHService, v2rayService *services.V2RayService) *CronjobService {
	// Criar diretório se não existir
	_ = os.MkdirAll(cronjobDirPath(), 0755)

	// Criar arquivo de cronjobs se não existir
	if _, err := os.Stat(cronjobFilePath()); os.IsNotExist(err) {
		if err := os.WriteFile(cronjobFilePath(), []byte("[]"), 0644); err != nil {
			log.Printf("Erro ao criar cronjobs.json: %v", err)
		}
	}

	return &CronjobService{
		cron:         cron.New(),
		sshService:   sshService,
		v2rayService: v2rayService,
	}
}

// Start inicia o serviço de cronjobs
func (cs *CronjobService) Start() error {
	// Execução e limpeza imediata no arranque para eliminar lixo pendente do boot anterior
	go cs.executeTestUserCronjobs()
	go cs.executeExpiredV2RayUsers()

	// Cronjob 1: Usuários de teste (a cada 5 minutos)
	_, err := cs.cron.AddFunc("*/5 * * * *", cs.executeTestUserCronjobs)
	if err != nil {
		return fmt.Errorf("erro ao adicionar cronjob de usuários teste: %v", err)
	}

	// Cronjob 2: Usuários expirados unificados via /etc/shadow (a cada 5 minutos)
	_, err = cs.cron.AddFunc("*/5 * * * *", cs.executeExpiredV2RayUsers)
	if err != nil {
		return fmt.Errorf("erro ao adicionar cronjob de usuários expirados: %v", err)
	}

	cs.cron.Start()
	log.Println("Serviço de cronjobs iniciado (Usuários Teste e Expirados: a cada 5 minutos).")
	return nil
}

// Stop para o serviço de cronjobs
func (cs *CronjobService) Stop() {
	cs.cron.Stop()
}

// AddTestCronjob adiciona um cronjob para usuário de teste
func (cs *CronjobService) AddTestCronjob(id, cronType string, hoursFromNow int) error {
	// Validar valor de horas (limitar ao teto máximo de 72 horas para testes)
	if hoursFromNow < 1 || hoursFromNow > 72 {
		return fmt.Errorf("horas inválidas: %d (deve estar entre 1 e 72)", hoursFromNow)
	}

	execTime := time.Now().UTC().Add(time.Duration(hoursFromNow) * time.Hour)

	// Validar que a data calculada é válida
	if execTime.IsZero() {
		return fmt.Errorf("data de execução inválida calculada")
	}

	cronjob := Cronjob{
		ID:       id,
		Type:     cronType,
		ExecTime: execTime.Format(time.RFC3339),
		Executed: false,
	}

	return cs.upsertCronjob(cronjob)
}

// AddV2RayCronjob adiciona um cronjob para usuário V2Ray
func (cs *CronjobService) AddV2RayCronjob(id, execTimeISO string) error {
	cronjob := Cronjob{
		ID:       id,
		Type:     "v2ray",
		ExecTime: execTimeISO,
		Executed: false,
	}

	return cs.addCronjob(cronjob)
}

// RemovePendingTestCronjobs remove tarefas pendentes de deleção para usuários de teste (SSH, V2Ray ou Combo).
// Aceita tanto usernames quanto UUIDs, resolvendo ambos para garantir que uma conta renovada nunca seja deletada pelo cronjob.
func (cs *CronjobService) RemovePendingTestCronjobs(identifiers []string) (int, error) {
	if len(identifiers) == 0 {
		return 0, nil
	}

	targets := make(map[string]struct{}, len(identifiers)*3)
	for _, id := range identifiers {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		targets[strings.ToLower(id)] = struct{}{}
		if cs.sshService != nil {
			if resolvedUser := cs.sshService.ResolveUsername(id); resolvedUser != "" {
				targets[strings.ToLower(resolvedUser)] = struct{}{}
			}
			if resolvedUUID := cs.sshService.ResolveUUID(id); resolvedUUID != "" {
				targets[strings.ToLower(resolvedUUID)] = struct{}{}
			}
		}
	}

	unlock, err := cs.lockCronjobStore()
	if err != nil {
		return 0, err
	}
	defer unlock()

	cronjobs, err := cs.loadCronjobs()
	if err != nil {
		return 0, err
	}

	filtered := make([]Cronjob, 0, len(cronjobs))
	removed := 0
	for _, job := range cronjobs {
		if job.Executed {
			continue
		}

		jobIDLower := strings.ToLower(job.ID)
		match := false
		if _, ok := targets[jobIDLower]; ok {
			match = true
		} else if cs.sshService != nil {
			if resolved := cs.sshService.ResolveUsername(job.ID); resolved != "" {
				if _, ok := targets[strings.ToLower(resolved)]; ok {
					match = true
				}
			}
			if resolvedUUID := cs.sshService.ResolveUUID(job.ID); resolvedUUID != "" {
				if _, ok := targets[strings.ToLower(resolvedUUID)]; ok {
					match = true
				}
			}
		}

		if match {
			removed++
			continue
		}
		filtered = append(filtered, job)
	}

	if removed == 0 {
		return 0, nil
	}

	log.Printf("🧹 Removido(s) %d agendamento(s) de teste do cronjob para: %s", removed, strings.Join(identifiers, ", "))
	return removed, cs.saveCronjobs(filtered)
}

// RemovePendingSSHTestCronjobs mantido para compatibilidade, delegando para RemovePendingTestCronjobs.
func (cs *CronjobService) RemovePendingSSHTestCronjobs(usernames []string) (int, error) {
	return cs.RemovePendingTestCronjobs(usernames)
}

// RemoveAllPendingTestCronjobs remove todas as tarefas pendentes de deleção de usuários de teste.
func (cs *CronjobService) RemoveAllPendingTestCronjobs() (int, error) {
	unlock, err := cs.lockCronjobStore()
	if err != nil {
		return 0, err
	}
	defer unlock()

	cronjobs, err := cs.loadCronjobs()
	if err != nil {
		return 0, err
	}

	filtered := make([]Cronjob, 0, len(cronjobs))
	removed := 0
	for _, job := range cronjobs {
		if !job.Executed {
			removed++
			continue
		}
		filtered = append(filtered, job)
	}

	if removed == 0 {
		return 0, nil
	}

	return removed, cs.saveCronjobs(filtered)
}

// RemoveAllPendingSSHTestCronjobs mantido para compatibilidade.
func (cs *CronjobService) RemoveAllPendingSSHTestCronjobs() (int, error) {
	return cs.RemoveAllPendingTestCronjobs()
}

// executeTestUserCronjobs executa cronjobs de usuários de teste (thread-safe)
func (cs *CronjobService) executeTestUserCronjobs() {
	unlock, err := cs.lockCronjobStore()
	if err != nil {
		log.Printf("Erro ao obter lock do store de cronjobs (execução agendada): %v", err)
		return
	}
	defer unlock()

	cronjobs, err := cs.loadCronjobs()
	if err != nil {
		log.Printf("Erro ao carregar cronjobs: %v", err)
		return
	}

	if len(cronjobs) == 0 {
		return
	}

	now := time.Now().UTC()
	activeCronjobs := make([]Cronjob, 0, len(cronjobs))
	var changed bool

	for i := range cronjobs {
		job := cronjobs[i]
		if job.Executed {
			// Não reter cronjobs já executados
			changed = true
			continue
		}

		// Validar e parsear tempo de execução
		execTime, err := time.Parse(time.RFC3339, job.ExecTime)
		if err != nil {
			log.Printf("❌ Cronjob com formato de data inválido removido - ID: %s, Tipo: %s, ExecTime: %s",
				job.ID, job.Type, job.ExecTime)
			changed = true
			continue
		}

		// Validar range razoável
		minTime := time.Now().UTC().AddDate(-1, 0, 0)
		maxTime := time.Now().UTC().AddDate(1, 0, 0)
		if execTime.Before(minTime) || execTime.After(maxTime) {
			log.Printf("❌ Cronjob com data fora do range removido - ID: %s, Tipo: %s, ExecTime: %s",
				job.ID, job.Type, execTime.Format(time.RFC3339))
			changed = true
			continue
		}

		// Se a data de execução for no passado ou agora
		if execTime.Before(now) || execTime.Equal(now) {
			if err := cs.executeCronjob(&job); err != nil {
				log.Printf("⚠️ Erro ao executar cronjob %s: %v", job.ID, err)
				// Se a data de execução estiver há mais de 24 horas no passado, purgar como lixo antigo
				if execTime.Before(now.Add(-24 * time.Hour)) {
					log.Printf("🧹 Purgando cronjob expirado/abandonado (>24h): %s (%s)", job.ID, job.Type)
					changed = true
					continue
				}
				// Manter para tentar novamente no próximo ciclo se for recente (<24h)
				activeCronjobs = append(activeCronjobs, job)
			} else {
				// Executado com sucesso ou usuário já inexistente.
				// Não adiciona em activeCronjobs -> removido imediatamente do arquivo!
				changed = true
				log.Printf("✅ Cronjob de teste finalizado e removido: %s (%s)", job.ID, job.Type)
			}
		} else {
			// Job futuro ainda aguardando data de execução
			activeCronjobs = append(activeCronjobs, job)
		}
	}

	// Se houve qualquer alteração (jobs executados, limpos ou inválidos), salvar lista ativa limpa
	if changed || len(activeCronjobs) != len(cronjobs) {
		if err := cs.saveCronjobs(activeCronjobs); err != nil {
			log.Printf("Erro ao salvar cronjobs atualizados: %v", err)
		}
	}
}

// executeExpiredUsers executa remoção periódica de usuários expirados (/etc/shadow)
func (cs *CronjobService) executeExpiredUsers() {
	result := cs.sshService.DeleteExpiredUsers()
	if result.TotalDeleted > 0 {
		log.Printf("🧹 [Cronjob] Limpeza automática de %d usuários expirados concluída", result.TotalDeleted)
	}
}

// executeExpiredSSHUsers mantido para compatibilidade
func (cs *CronjobService) executeExpiredSSHUsers() {
	cs.executeExpiredUsers()
}

// executeExpiredV2RayUsers limpa expirados do config.json e do sistema Unix
func (cs *CronjobService) executeExpiredV2RayUsers() {
	if cs.v2rayService != nil && cs.v2rayService.HasActiveJSONService() {
		_ = cs.v2rayService.RemoveExpiredUsers()
	}
	cs.executeExpiredUsers()
}

// executeCronjob executa um cronjob específico
func (cs *CronjobService) executeCronjob(job *Cronjob) error {
	switch job.Type {
	case "ssh", "v2ray", "user":
		// Resolver UUID antes de remover a conta Unix, pois o UUID vive no GECOS.
		targetUsername := cs.sshService.ResolveUsername(job.ID)
		targetUUID := cs.sshService.ResolveUUID(job.ID)
		if targetUUID == "" {
			targetUUID = cs.sshService.ResolveUUID(targetUsername)
		}
		if cs.v2rayService != nil && targetUUID != "" && (job.Type == "v2ray" || job.Type == "user") && cs.v2rayService.HasActiveJSONService() {
			_ = cs.v2rayService.DeleteUsers([]string{targetUUID})
		}

		// Deletar usuário do /etc/passwd e /etc/shadow
		result := cs.sshService.DeleteUsers([]string{targetUsername})
		if result.Error {
			// Se o usuário já não existia ou já havia sido deletado antes, considerar sucesso (tarefa concluída)
			allAlreadyDeletedOrNotFound := true
			for _, d := range result.Details {
				if d.Username == targetUsername {
					if d.Success || strings.Contains(d.Message, "does not exist") || strings.Contains(d.Message, "already deleted") {
						continue
					}
				}
				allAlreadyDeletedOrNotFound = false
			}
			if !allAlreadyDeletedOrNotFound {
				return fmt.Errorf("falha ao deletar usuário teste %s: %s", job.ID, result.Message)
			}
		}
		log.Printf("Usuário teste concluído/removido: %s (%s)", job.ID, job.Type)

	default:
		return fmt.Errorf("tipo de cronjob desconhecido: %s", job.Type)
	}

	return nil
}

// addCronjob adiciona um cronjob ao arquivo (thread-safe)
func (cs *CronjobService) addCronjob(cronjob Cronjob) error {
	unlock, err := cs.lockCronjobStore()
	if err != nil {
		return err
	}
	defer unlock()

	cronjobs, err := cs.loadCronjobs()
	if err != nil {
		return err
	}

	cronjobs = append(cronjobs, cronjob)
	return cs.saveCronjobs(cronjobs)
}

// upsertCronjob substitui jobs pendentes do mesmo ID+tipo e grava o novo horário.
func (cs *CronjobService) upsertCronjob(cronjob Cronjob) error {
	unlock, err := cs.lockCronjobStore()
	if err != nil {
		return err
	}
	defer unlock()

	cronjobs, err := cs.loadCronjobs()
	if err != nil {
		return err
	}

	replaced := 0
	filtered := make([]Cronjob, 0, len(cronjobs)+1)
	for _, job := range cronjobs {
		if job.ID == cronjob.ID && job.Type == cronjob.Type && !job.Executed {
			replaced++
			continue
		}
		filtered = append(filtered, job)
	}
	filtered = append(filtered, cronjob)

	if replaced > 0 {
		log.Printf("⏰ Cronjob de teste atualizado: %s (%s) — %d pendente(s) substituído(s), novo execTime=%s",
			cronjob.ID, cronjob.Type, replaced, cronjob.ExecTime)
	}

	return cs.saveCronjobs(filtered)
}

// loadCronjobs carrega cronjobs do arquivo JSON
func (cs *CronjobService) loadCronjobs() ([]Cronjob, error) {
	data, err := os.ReadFile(cronjobFilePath())
	if err != nil {
		return nil, err
	}

	var cronjobs []Cronjob
	if err := json.Unmarshal(data, &cronjobs); err != nil {
		return nil, err
	}

	return cronjobs, nil
}

// saveCronjobs salva cronjobs no arquivo JSON
func (cs *CronjobService) saveCronjobs(cronjobs []Cronjob) error {
	data, err := json.MarshalIndent(cronjobs, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(cronjobFilePath(), data, 0644)
}

// cleanExecutedCronjobs remove cronjobs já executados
func (cs *CronjobService) cleanExecutedCronjobs() {
	cronjobs, err := cs.loadCronjobs()
	if err != nil {
		log.Printf("Erro ao carregar cronjobs para limpeza: %v", err)
		return
	}

	// Filtrar apenas os não executados
	activeCronjobs := []Cronjob{}
	for _, job := range cronjobs {
		if !job.Executed {
			activeCronjobs = append(activeCronjobs, job)
		}
	}

	// Salvar apenas os ativos
	if err := cs.saveCronjobs(activeCronjobs); err != nil {
		log.Printf("Erro ao salvar cronjobs após limpeza: %v", err)
	}
}
