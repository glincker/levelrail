package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRun_MonitorsCreateFromTarget(t *testing.T) {
	var sent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			_, _ = w.Write([]byte(`[{"id":"chn_ops","name":"ops"}]`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		sent = string(body)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":"mon_1","name":"n","kind":"k","interval_seconds":60}`))
	}))
	t.Cleanup(srv.Close)

	tests := []struct {
		args []string
		want []string
	}{
		{[]string{"https://example.com/health"}, []string{`"kind":"http"`, `"name":"example.com"`, `"url":"https://example.com/health"`}},
		{[]string{"example.com:443"}, []string{`"kind":"tls"`, `"host":"example.com"`, `"port":443`, `"interval_seconds":86400`}},
		{[]string{"example.com:443", "--interval", "2h"}, []string{`"interval_seconds":7200`}},
		{[]string{"tcp://db.internal:443"}, []string{`"kind":"tcp"`, `"port":443`}},
		{[]string{"[2001:db8::1]:5432"}, []string{`"kind":"tcp"`, `"host":"2001:db8::1"`}},
		{[]string{"[2001:db8::1]"}, []string{`"kind":"ping"`, `"host":"2001:db8::1"`}},
		{[]string{"example.com", "--kind", "dns", "--name", "zone"}, []string{`"kind":"dns"`, `"name":"zone"`}},
		{[]string{"example.com", "--port", "8080"}, []string{`"kind":"tcp"`, `"port":8080`}},
		{[]string{"example.com/health"}, nil},
		{[]string{"https://admin:s3cret@example.com"}, nil},
		{[]string{"admin:s3cret@example.com"}, nil},
		{[]string{"https://example.com", "--kind", "ping"}, nil},
		{[]string{"example.com:443", "--port", "80"}, nil},
	}
	for _, tc := range tests {
		sent = ""
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append([]string{"monitors", "create", "--api-url", srv.URL, "--token", "t"}, tc.args...), &out, &errb, envMap())
		if strings.Contains(out.String()+errb.String(), "s3cret") {
			t.Errorf("%v: the password was printed: %s", tc.args, errb.String())
		}
		if tc.want == nil {
			if code != exitValidation || sent != "" {
				t.Errorf("%v: code = %d, request = %q, want a refusal before any request", tc.args, code, sent)
			}
			continue
		}
		if code != exitOK {
			t.Fatalf("%v: code = %d, stderr = %s", tc.args, code, errb.String())
		}
		for _, w := range tc.want {
			if !strings.Contains(sent, w) {
				t.Errorf("%v: request %s lacks %s", tc.args, sent, w)
			}
		}
		if !strings.Contains(errb.String(), "read ") || !strings.Contains(errb.String(), "--channel chn_ops --kind monitor_down") {
			t.Errorf("%v: stderr = %q", tc.args, errb.String())
		}
	}
}

func TestRun_MonitorsOffSaysHowToTurnThemOn(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"not found"}`))
	}))
	t.Cleanup(srv.Close)

	for _, args := range [][]string{{"list"}, {"create", "example.com"}} {
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append(append([]string{"monitors"}, args...), "--api-url", srv.URL, "--token", "t"), &out, &errb, envMap())
		if code == exitOK || !strings.Contains(errb.String(), "settings runtime set monitors.enabled true") || strings.Contains(errb.String(), "apps list") {
			t.Errorf("%v: code = %d, stderr = %q", args, code, errb.String())
		}
	}
}
