package utils

import "testing"

func TestTrafficQuotaGECOS(t *testing.T) {
	for _, gecos := range []string{"limit=2,traffic_limit_bytes=1073741824,uuid=550e8400-e29b-41d4-a716-446655440000", "limit=2,traffic_limit=1073741824"} {
		if got := ParseTrafficLimitGECOS(gecos); got != 1073741824 {
			t.Fatalf("quota = %d", got)
		}
		updated := SetTrafficLimitGECOS(gecos, 42)
		if ParseTrafficLimitGECOS(updated) != 42 || ParseLimitGECOS(updated) != 2 || ParseUUIDGECOS(updated) != ParseUUIDGECOS(gecos) {
			t.Fatalf("metadata lost: %s", updated)
		}
		cleared := SetTrafficLimitGECOS(updated, 0)
		if ParseTrafficLimitGECOS(cleared) != 0 || ParseLimitGECOS(cleared) != 2 {
			t.Fatalf("clear failed: %s", cleared)
		}
	}
	for _, gecos := range []string{"", "traffic_limit_bytes=-1", "traffic_limit_bytes=invalid", "traffic_limit_bytes=9223372036854775808"} {
		if got := ParseTrafficLimitGECOS(gecos); got != 0 {
			t.Fatalf("invalid quota %q = %d", gecos, got)
		}
	}
}
