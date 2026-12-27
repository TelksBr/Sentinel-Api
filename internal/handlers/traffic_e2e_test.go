package handlers

import (
	"api-v2/internal/services"
	"api-v2/internal/utils"
	"github.com/gin-gonic/gin"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// Optional test server for the panel integration fixture, isolated from system accounts.
func TestTrafficIntegrationFixture(t *testing.T) {
	socket := os.Getenv("TEST_TRAFFIC_SOCKET")
	if socket == "" {
		t.Skip("requires a test proxy socket")
	}
	dir := t.TempDir()
	for file, data := range map[string]string{"passwd": "alice:x:1001:1001::/nonexistent:/bin/false\n", "shadow": "alice:!:19800:0:99999:7:::\n", "group": "alice:x:1001:\n", "gshadow": "alice:!::\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	service := services.NewSSHService()
	service.SetStore(utils.NewUnixStore(dir))
	h := NewSSHHandlers(service, nil)
	h.trafficSocket = socket
	router := gin.New()
	router.POST("/user/:username/traffic/reset", h.ResetTraffic)
	router.PUT("/user/:username", h.UpdateUser)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(socket+".addr", []byte(listener.Addr().String()), 0600); err != nil {
		t.Fatal(err)
	}
	t.Fatal(http.Serve(listener, router))
}
