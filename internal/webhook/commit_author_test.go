package webhook

import "testing"

func TestParsePushEventAuthorEmail(t *testing.T) {
	ev, err := ParsePushEvent([]byte(`{"ref":"refs/heads/main","after":"abc","head_commit":{"id":"abc","author":{"name":"A","email":"a@example.com"}}}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if ev.HeadAuthorEmail != "a@example.com" {
		t.Errorf("email = %q", ev.HeadAuthorEmail)
	}
}
