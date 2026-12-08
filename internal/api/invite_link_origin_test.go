package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// With no public URL configured the inviter still gets a usable link, and the mailed link never follows a request header.
func TestHandleCreateInvite_LinkIsAbsoluteWithoutPublicURL(t *testing.T) {
	tests := []struct {
		name, remote, host, forwardedHost, want string
	}{
		{name: "request host", remote: "192.0.2.1:1234", host: "10.0.0.5:8443", want: "http://10.0.0.5:8443/accept-invite#token="},
		{name: "forwarded host from untrusted peer is ignored", remote: "192.0.2.1:1234", host: "10.0.0.5", forwardedHost: "evil.test", want: "http://10.0.0.5/accept-invite#token="},
		{name: "forwarded host from loopback proxy", remote: "127.0.0.1:1234", host: "127.0.0.1:18680", forwardedHost: "panel.example.com", want: "http://panel.example.com/accept-invite#token="},
		{name: "unsafe host falls back to a path", remote: "192.0.2.1:1234", host: "evil.test@10.0.0.5", want: "/accept-invite#token="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sender := newFakeEmailSender()
			rt, db := newTestRouterWithEmailSender(t, sender)
			req := authedRequest(t, loginTestSession(t, rt, db), http.MethodPost, "/api/v1/invites", createInviteBody("new@example.com", RoleViewer))
			req.RemoteAddr, req.Host = tt.remote, tt.host
			if tt.forwardedHost != "" {
				req.Header.Set("X-Forwarded-Host", tt.forwardedHost)
			}
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			var resp createInviteResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatalf("unmarshal response: %v", err)
			}
			if !strings.HasPrefix(resp.Link, tt.want) {
				t.Errorf("Link = %q, want prefix %q", resp.Link, tt.want)
			}
			body := waitForSend(t, sender.calls).body
			for _, h := range []string{"10.0.0.5", "evil.test", "panel.example.com"} {
				if strings.Contains(body, h) {
					t.Errorf("mailed body follows request header %q: %s", h, body)
				}
			}
		})
	}
}
