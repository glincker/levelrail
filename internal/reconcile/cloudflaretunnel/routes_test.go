package cloudflaretunnel

import (
	"testing"
	"time"
)

func TestRoutesFlagsRecentOriginErrors(t *testing.T) {
	logs := `2026-12-22T17:00:00Z INF Updated to new configuration config="{\"ingress\":[{\"hostname\":\"nas.example.com\",\"service\":\"http://host.docker.internal:8080\"},{\"service\":\"http_status:404\"}]}" version=1
2026-12-22T17:01:00Z ERR  error="Unable to reach the origin service: dial tcp 172.17.0.1:8080: connect: connection refused" originService=http://host.docker.internal:8080`
	now := time.Date(2026, 12, 22, 17, 2, 0, 0, time.UTC)
	got := Routes(logs, now)
	if len(got) != 1 || got[0].Error != OriginRefused {
		t.Fatalf("routes = %+v", got)
	}
	if later := Routes(logs, now.Add(time.Hour)); later[0].Error != "" {
		t.Fatalf("old error still reported: %+v", later)
	}
}
