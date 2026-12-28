package alerting

import (
	"net/url"
	"testing"
)

func TestParseExternal(t *testing.T) {
	for _, tc := range []struct {
		name, body, query string
		want              ExternalSignal
		wantErr           bool
	}{
		{name: "generic", body: `{"title":"Disk full","key":"nas-disk","severity":"critical"}`,
			want: ExternalSignal{Key: "nas-disk", Title: "Disk full", Severity: SeverityCritical, Firing: true}},
		{name: "resolved", body: `{"title":"Disk full","key":"nas-disk","status":"ok"}`,
			want: ExternalSignal{Key: "nas-disk", Title: "Disk full", Severity: SeverityWarning}},
		{name: "grafana", body: `{"status":"firing","alerts":[{"status":"firing","fingerprint":"ab","labels":{"alertname":"High CPU"}}]}`,
			want: ExternalSignal{Key: "ab", Title: "High CPU", Severity: SeverityWarning, Firing: true}},
		{name: "query only", query: "title=backup&status=resolved",
			want: ExternalSignal{Key: "backup", Title: "backup", Severity: SeverityWarning}},
		{name: "no title", body: `{}`, wantErr: true},
		{name: "not json", body: `hello`, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, err := url.ParseQuery(tc.query)
			if err != nil {
				t.Fatal(err)
			}
			got, err := ParseExternal([]byte(tc.body), q, SeverityWarning)
			if tc.wantErr {
				if err == nil {
					t.Fatal("want error")
				}
				return
			}
			if err != nil || len(got) != 1 || got[0] != tc.want {
				t.Fatalf("got %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
}
