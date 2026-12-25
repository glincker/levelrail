package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppPublicURL(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPublicHost("203.0.113.5"))
	for _, svc := range []store.DesiredService{
		{Name: "named", Image: "a:1", Port: 80, Domains: []string{"a.example.com", "b.example.com"}},
		{Name: "auto", Image: "a:1", Port: 80},
		{Name: "game", Image: "a:1", PublishedPorts: []store.PublishedPort{{ContainerPort: 25565, HostPort: 25565, Protocol: "tcp"}}},
	} {
		if err := db.SaveDesiredService(t.Context(), svc); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{
		"named": "https://a.example.com", "auto": "https://auto.203-0-113-5.sslip.io", "game": "", "missing": "",
	} {
		if got := rt.AppPublicURL(t.Context(), name); got != want {
			t.Errorf("AppPublicURL(%s) = %q, want %q", name, got, want)
		}
	}
}
