package services

import (
	"api-v2/internal/utils"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestDetailedResponsePreservesOfflineTrafficAndPrecision(t *testing.T) {
	var raw utils.ProxyOnlinesResult
	if err := json.Unmarshal([]byte(`{"total":0,"users":{},"proxy_version":"2.3.88","traffic":{"schema_version":1,"available":true,"sampled_at":"2026-12-27T00:00:00Z","users":{"alice":{"used_bytes":"9007199254740993","limit_bytes":"0"}}}}`), &raw); err != nil {
		t.Fatal(err)
	}
	m := NewMonitorService("")
	m.proxyVersion = raw.ProxyVersion
	m.traffic = raw.Traffic
	m.cacheExpiry = time.Now().Add(time.Minute)
	response := m.GetDetailedOnlineUsers()
	data, err := json.Marshal(response)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"used_bytes":"9007199254740993"`) || response.TotalUsers != 0 || response.ProxyVersion != "2.3.88" {
		t.Fatalf("response: %s", data)
	}
	legacy := NewMonitorService("")
	legacy.cacheExpiry = time.Now().Add(time.Minute)
	if legacy.GetDetailedOnlineUsers().Traffic != nil {
		t.Fatal("legacy proxy must not advertise traffic")
	}
}
