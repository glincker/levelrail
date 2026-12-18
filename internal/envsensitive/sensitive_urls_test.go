package envsensitive_test

import (
	"testing"

	"github.com/glincker/levelrail/internal/envsensitive"
)

func TestValueURLCredentials(t *testing.T) {
	secret := []string{
		"https://ghp_abcdefghij0123456789@github.com/o/r.git",
		"postgres://user:pa/ss#word@db:5432/app",
		"redis://:p%40ss@cache:6379",
		"https://api.example.com/v1?api_key=abc123",
		"https://hooks.slack.com/services/T000/B000/XXXXXXXX",
		"https://discord.com/api/webhooks/123/abcdef",
		"https://discordapp.com/api/webhooks/123/abcdef",
		"https://outlook.office.com/webhook/abc/IncomingWebhook/def",
		"https://api.telegram.org/bot123:ABC/sendMessage",
	}
	for _, v := range secret {
		if !envsensitive.URLCredentials(v) {
			t.Errorf("want sensitive: %s", v)
		}
	}
	for _, v := range []string{"ssh://git@github.com:org/repo.git", "https://example.com/list?sort_key=name"} {
		if envsensitive.Value("URL", v) {
			t.Errorf("non strict must keep old behavior: %s", v)
		}
	}
	for _, v := range []string{"https://example.com/path?page=2", "http://db:5432/app", "https://example.com/@user"} {
		if envsensitive.Value("URL", v) {
			t.Errorf("want plain: %s", v)
		}
	}
	if !envsensitive.URLCredentials("https://user@example.com/x") || envsensitive.Value("U", "https://user@example.com/x") {
		t.Error("strict check must flag any userinfo, Value must keep plain usernames")
	}
}
