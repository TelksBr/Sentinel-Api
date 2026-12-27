package handlers

import (
	"api-v2/internal/services"
	"api-v2/internal/utils"
	"github.com/gin-gonic/gin"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrafficResetEndpoint(t *testing.T) {
	dir := t.TempDir()
	for file, data := range map[string]string{"passwd": "alice:x:1001:1001::/nonexistent:/bin/false\n", "shadow": "alice:!:19800:0:99999:7:::\n", "group": "alice:x:1001:\n", "gshadow": "alice:!::\n"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	service := services.NewSSHService()
	service.SetStore(utils.NewUnixStore(dir))
	h := NewSSHHandlers(service, nil)
	h.trafficSocket = filepath.Join(dir, "missing.sock")
	router := gin.New()
	router.POST("/user/:username/traffic/reset", h.ResetTraffic)
	for _, tc := range []struct {
		user, id string
		status   int
	}{
		{"alice", "bad", 400}, {"root", strings.Repeat("a", 32), 400}, {"missing", strings.Repeat("a", 32), 400}, {"alice", strings.Repeat("a", 32), 503},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("POST", "/user/"+tc.user+"/traffic/reset", strings.NewReader("{\"operation_id\":\""+tc.id+"\"}")))
		if w.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.user, w.Code, w.Body.String())
		}
	}
}
