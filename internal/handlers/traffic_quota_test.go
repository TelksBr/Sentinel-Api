package handlers_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"api-v2/internal/handlers"
	"api-v2/internal/utils"
)

func TestTrafficQuotaAccountLifecycle(t *testing.T) {
	router, service, cleanup := setupTestRouter(t)
	defer cleanup()
	const uuid = "550e8400-e29b-41d4-a716-446655440000"
	const nextUUID = "6ba7b810-9dad-41d1-80b4-00c04fd430c8"
	const quota int64 = 9007199254740993
	send := func(method, path, body string) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body.String())
		}
	}
	check := func(name string, want int64, wantUUID string, wantLimit int) {
		t.Helper()
		store := service.GetStore()
		if err := store.Load(); err != nil {
			t.Fatal(err)
		}
		for _, entry := range store.Passwd {
			if entry.Username == name {
				if got := utils.ParseTrafficLimitGECOS(entry.GECOS); got != want {
					t.Fatalf("quota %s = %d, want %d; %s", name, got, want, entry.GECOS)
				}
				if utils.ParseUUIDGECOS(entry.GECOS) != wantUUID || utils.ParseLimitGECOS(entry.GECOS) != wantLimit {
					t.Fatalf("metadata lost: %s", entry.GECOS)
				}
				return
			}
		}
		t.Fatalf("account %s missing", name)
	}
	for _, profile := range []struct{ name, auth string }{
		{"quota_ssh", `"password":"secret123"`},
		{"quota_v2ray", `"uuid":"` + uuid + `"`},
		{"quota_hybrid", `"password":"secret123","uuid":"` + uuid + `"`},
	} {
		send("POST", "/user", fmt.Sprintf(`[{"username":%q,%s,"validate":30,"limit":2,"traffic_limit_bytes":%d}]`, profile.name, profile.auth, quota))
		wantUUID := ""
		if profile.name != "quota_ssh" {
			wantUUID = uuid
		}
		check(profile.name, quota, wantUUID, 2)
	}
	send("PUT", "/user/quota_hybrid", `{"limit":5,"uuid":"`+nextUUID+`"}`)
	check("quota_hybrid", quota, nextUUID, 5)
	send("PUT", "/user/"+nextUUID, `{"traffic_limit_bytes":1073741824}`)
	check("quota_hybrid", 1073741824, nextUUID, 5)
	send("PUT", "/user/quota_hybrid", `{"password":"changed123","validate":60}`)
	check("quota_hybrid", 1073741824, nextUUID, 5)
	send("POST", "/user", `[{"username":"quota_hybrid","password":"secret123","uuid":"`+nextUUID+`","validate":30,"limit":5}]`)
	check("quota_hybrid", 1073741824, nextUUID, 5)
	send("PUT", "/user/quota_hybrid", `{"traffic_limit_bytes":0}`)
	check("quota_hybrid", 0, nextUUID, 5)
	send("POST", "/ssh_user/test", fmt.Sprintf(`{"username":"quota_test","password":"secret123","time":2,"traffic_limit_bytes":%d}`, quota))
	check("quota_test", quota, "", 0)
	send("POST", "/user/test", fmt.Sprintf(`[{"uuid":"%s","time":2,"traffic_limit_bytes":%d}]`, nextUUID, quota))
	check("v2ray_6ba7b810", quota, nextUUID, 0)
	// Legacy V2Ray creation is routed to the unified Unix account service.
	router.POST("/v2ray_user", handlers.NewSSHHandlers(service, nil).CreateLegacyV2RayUsers)
	send("POST", "/v2ray_user", `[{"uuid":"`+uuid+`","expiration_date":"2099-01-01T00:00:00Z","traffic_limit_bytes":12345}]`)
	check("v2ray_550e8400", 12345, uuid, 0)
}

func TestTrafficQuotaRejectsInvalidValues(t *testing.T) {
	router, service, cleanup := setupTestRouter(t)
	defer cleanup()
	router.POST("/v2ray_user", handlers.NewSSHHandlers(service, nil).CreateLegacyV2RayUsers)
	for _, value := range []string{"-1", "1.5", `"100"`, "9223372036854775808", "true"} {
		for _, route := range []struct{ method, path, body string }{
			{"POST", "/user", `[{"username":"invalid_quota","password":"secret123","validate":30,"traffic_limit_bytes":` + value + `}]`},
			{"POST", "/user/test", `{"username":"invalid_quota","password":"secret123","time":2,"traffic_limit_bytes":` + value + `}`},
			{"POST", "/user/test", `[{"uuid":"550e8400-e29b-41d4-a716-446655440000","time":2,"traffic_limit_bytes":` + value + `}]`},
			{"PUT", "/user/expired_user", `{"traffic_limit_bytes":` + value + `}`},
			{"POST", "/v2ray_user", `[{"uuid":"550e8400-e29b-41d4-a716-446655440000","expiration_date":"2099-01-01T00:00:00Z","traffic_limit_bytes":` + value + `}]`},
		} {
			t.Run(route.method+route.path+value, func(t *testing.T) {
				req := httptest.NewRequest(route.method, route.path, strings.NewReader(route.body))
				req.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				router.ServeHTTP(w, req)
				if w.Code != http.StatusBadRequest {
					t.Fatalf("got %d: %s", w.Code, w.Body.String())
				}
			})
		}
	}
	if err := service.GetStore().Load(); err != nil {
		t.Fatal(err)
	}
	for _, entry := range service.GetStore().Passwd {
		if entry.Username == "invalid_quota" || entry.Username == "v2ray_550e8400" {
			t.Fatalf("invalid request created %s", entry.Username)
		}
	}
}
