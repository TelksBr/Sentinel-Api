package handlers

import (
	"api-v2/internal/utils"
	"bufio"
	"fmt"
	"github.com/gin-gonic/gin"
	"net"
	"regexp"
	"time"
)

var operationPattern = regexp.MustCompile("^[a-f0-9]{32}$")
var trafficUserPattern = regexp.MustCompile("^[a-zA-Z0-9_.-]+$")

func (h *SSHHandlers) ResetTraffic(c *gin.Context) {
	var input struct {
		Operation string `json:"operation_id"`
	}
	if c.ShouldBindJSON(&input) != nil || !operationPattern.MatchString(input.Operation) {
		HandleBadRequest(c, "operation_id inválido")
		return
	}
	user := h.sshService.ResolveUsername(c.Param("username"))
	if !trafficUserPattern.MatchString(user) || utils.IsReservedUsername(user) {
		HandleBadRequest(c, "Usuário inválido")
		return
	}
	store := h.sshService.GetStore()
	unlock, err := store.Lock()
	if err != nil {
		c.JSON(503, gin.H{"success": false})
		return
	}
	defer unlock()
	if store.Load() != nil {
		c.JSON(503, gin.H{"success": false})
		return
	}
	if _, ok := store.GetPasswdEntry(user); !ok || store.IsSystemUser(user) {
		HandleBadRequest(c, "Conta inválida")
		return
	}
	path := h.trafficSocket
	if path == "" {
		path = "/run/proxy.sock"
	}
	if err := resetCounter(path, user, input.Operation); err != nil {
		c.JSON(503, gin.H{"success": false, "message": "Reset sem confirmação do proxy"})
		return
	}
	c.JSON(200, gin.H{"success": true, "operation_id": input.Operation})
}

func resetCounter(path, user, id string) error {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err = fmt.Fprintf(conn, "RESET_TRAFFIC %s %s\n", user, id); err != nil {
		return err
	}
	reply, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil || reply != "OK\n" {
		return fmt.Errorf("reset unconfirmed")
	}
	return nil
}
