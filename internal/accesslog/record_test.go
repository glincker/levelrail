package accesslog

import (
	"encoding/json"
	"testing"
	"time"
)

func TestRecordGoldenJSON(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cases := []struct {
		name string
		rec  AccessRecord
		want string
	}{
		{"full", AccessRecord{Time: at, Host: "a.example", Method: "GET", Path: "/x", Status: 502, Millis: 12.5, BytesIn: 3, BytesOut: 4, RequestID: "rid", TraceID: "tid", Upstream: true, Cold: true, Referrer: "r", UserAgent: "ua"},
			`{"time":"2026-01-02T03:04:05Z","host":"a.example","method":"GET","path":"/x","status":502,"duration_ms":12.5,"bytes_in":3,"bytes_out":4,"request_id":"rid","trace_id":"tid","upstream_error":true,"cold_start":true}`},
		{"minimal", AccessRecord{Time: at, Host: "a.example", Method: "GET", Path: "/x", Status: 200},
			`{"time":"2026-01-02T03:04:05Z","host":"a.example","method":"GET","path":"/x","status":200,"duration_ms":0,"bytes_in":0,"bytes_out":0,"request_id":""}`},
	}
	for _, c := range cases {
		b, err := json.Marshal(c.rec)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != c.want {
			t.Errorf("%s: got %s", c.name, b)
		}
	}
}
