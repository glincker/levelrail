package cloudflarehub

import "testing"

func TestMergeIngressKeepsOriginSettings(t *testing.T) {
	current := []any{
		map[string]any{"hostname": "a.example.com", "service": "https://old", "originRequest": map[string]any{"originServerName": "a.example.com", "connectTimeout": 10}},
		map[string]any{"service": "http_status:503"},
	}
	got := mergeIngress(current, []cfIngressRule{
		{Hostname: "a.example.com", Service: "https://new"},
		{Hostname: "b.example.com", Service: "https://new", Origin: &OriginSettings{ServerName: "b.example.com", NoTLSVerify: true}},
	})
	if len(got) != 3 {
		t.Fatalf("rules = %v", got)
	}
	a := got[0].(map[string]any)
	origin, _ := a["originRequest"].(map[string]any)
	if a["service"] != "https://new" || origin["originServerName"] != "a.example.com" || origin["connectTimeout"] != 10 {
		t.Fatalf("existing origin settings lost: %v", a)
	}
	b := got[1].(map[string]any)["originRequest"].(map[string]any)
	if b["noTLSVerify"] != true || b["originServerName"] != "b.example.com" {
		t.Fatalf("new origin = %v", b)
	}
	if got[2].(map[string]any)["service"] != "http_status:503" {
		t.Fatalf("catch all replaced: %v", got[2])
	}
}
