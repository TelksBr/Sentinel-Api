package utils

import "time"

// Byte counters remain decimal strings throughout the API to preserve int64 precision.
type ProxyTrafficUser struct {
	UUID       string `json:"uuid,omitempty"`
	UsedBytes  int64  `json:"used_bytes,string"`
	LimitBytes int64  `json:"limit_bytes,string"`
}

type ProxyTrafficSnapshot struct {
	SchemaVersion int                         `json:"schema_version"`
	Available     bool                        `json:"available"`
	SampledAt     time.Time                   `json:"sampled_at"`
	Users         map[string]ProxyTrafficUser `json:"users"`
}
