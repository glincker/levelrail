package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"
)

func TestApplyForgePreset_FixesHostAndRefusesOthers(t *testing.T) {
	kind, u, msg := applyForgePreset("codeberg", "")
	if kind != gitProviderForgejo || u != "https://codeberg.org" || msg != "" {
		t.Fatalf("got %q %q %q", kind, u, msg)
	}
	if _, _, msg := applyForgePreset("codeberg", "https://git.example.com"); msg == "" {
		t.Error("a private instance URL must be refused for codeberg")
	}
	if kind, u, _ := applyForgePreset("gitea", "https://g.example.com"); kind != "gitea" || u != "https://g.example.com" {
		t.Errorf("non-preset changed: %q %q", kind, u)
	}
}

func TestVerifyGitPushWebhookAuth_ForgejoHeaders(t *testing.T) {
	body := []byte(`{"ref":"refs/heads/main"}`)
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(body)
	sig := hex.EncodeToString(mac.Sum(nil))
	for _, name := range []string{"X-Forgejo-Signature", "X-Gitea-Signature", "X-Hub-Signature-256"} {
		h := http.Header{}
		v := sig
		if name == "X-Hub-Signature-256" {
			v = "sha256=" + sig
		}
		h.Set(name, v)
		if !verifyGitPushWebhookAuth("s3cret", body, h) {
			t.Errorf("%s: valid signature rejected", name)
		}
		if verifyGitPushWebhookAuth("other", body, h) {
			t.Errorf("%s: wrong secret accepted", name)
		}
	}
	h := http.Header{}
	h.Set("X-Forgejo-Event-Type", "push")
	if p, ev, _ := detectWebhookProviderAndEvent(h); p != "gitea" || ev != "push" {
		t.Errorf("event-only forgejo header = %q %q", p, ev)
	}
}
