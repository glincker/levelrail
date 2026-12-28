package cloudflarehub

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestBuildProtectPlanTunnelStep(t *testing.T) {
	onTunnel := []DNSFact{{Name: "p.example.com", Type: "CNAME", Content: "abc" + tunnelCNAMESuffix}}
	cases := []struct {
		name  string
		facts ProtectFacts
		want  bool
	}{
		{"nothing serves the host", ProtectFacts{}, true},
		{"built-in connector runs", ProtectFacts{TunnelConnector: true}, false},
		{"host already on a tunnel", ProtectFacts{DNS: onTunnel}, false},
	}
	for _, c := range cases {
		c.facts.Hostname = "p.example.com"
		p := BuildProtectPlan("p1", ProtectPlanInput{Hostname: "p.example.com", Zone: "example.com"}, c.facts, nil, 10)
		if got := slices.ContainsFunc(p.Steps, func(s ProtectStep) bool { return s.ID == StepTunnel }); got != c.want {
			t.Errorf("%s: tunnel step = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestProtectDNSStepRoutesTheConnectorTunnel(t *testing.T) {
	ingress := []map[string]any{{"hostname": "keep.example.com", "service": "http://keep"}, {"service": "http_status:404"}}
	record := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/cfd_tunnel/mine/configurations"):
			if r.Method == http.MethodPut {
				var body struct {
					Config struct {
						Ingress []map[string]any `json:"ingress"`
					} `json:"config"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				ingress = body.Config.Ingress
			}
			out, _ := json.Marshal(map[string]any{"success": true, "result": map[string]any{"config": map[string]any{"ingress": ingress}}})
			_, _ = w.Write(out)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/dns_records"):
			b, _ := io.ReadAll(r.Body)
			record = string(b)
			_, _ = fmt.Fprint(w, `{"success":true,"result":{"id":"rec1"}}`)
		case r.Method == http.MethodDelete:
			_, _ = fmt.Fprint(w, `{"success":true,"result":{}}`)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	a := &Applier{C: NewConsole("tok-" + t.Name()).WithBase(srv.URL), AccountID: "acc", Origin: "http://origin",
		ResolveZone:       func(context.Context, string) (string, error) { return "z1", nil },
		ConnectorTunnelID: func(context.Context) (string, error) { return "mine", nil }}
	st := &RolloutState{Steps: []StoredStep{{RolloutStep: RolloutStep{ID: StepDNS, Status: StepStatusPending}}}}
	if _, err := a.Apply(context.Background(), ApplyInput{Hostname: "p.example.com", Zone: "example.com"}, st); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(record, "mine"+tunnelCNAMESuffix) || len(ingress) != 3 || ingress[1]["hostname"] != "p.example.com" || ingress[1]["service"] != "http://origin" {
		t.Fatalf("record %s ingress %v", record, ingress)
	}
	if n := a.Revert(context.Background(), st); n != 0 || len(ingress) != 2 || ingress[0]["hostname"] != "keep.example.com" {
		t.Fatalf("revert failed=%d ingress %v", n, ingress)
	}
}
