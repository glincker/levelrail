package application

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppRefValueOutsideProjects(t *testing.T) {
	consumer := &store.DesiredService{Name: "web", AppID: "web"}
	other := &store.DesiredService{Name: "x", AppID: "x", Domains: []string{"x.example.com"}}
	if _, err := AppRefValue(consumer, other, "url", nil); err == nil {
		t.Error("two apps without a project are not in the same one")
	}
	other.AppID = "web"
	if _, err := AppRefValue(consumer, other, "url", nil); err != nil {
		t.Errorf("a part of the same app: %v", err)
	}
}

func TestAppRefValue(t *testing.T) {
	consumer := &store.DesiredService{Name: "shop-web", AppID: "shop", ProjectID: "p"}
	target := &store.DesiredService{Name: "shop-api", AppID: "shop", ProjectID: "p", Port: 8080, Domains: []string{"api.example.com"}}
	for field, want := range map[string]string{"url": "https://api.example.com", "internal_url": "http://api:8080"} {
		if got, err := AppRefValue(consumer, target, field, nil); err != nil || got != want {
			t.Errorf("%s = %q, %v; want %q", field, got, err, want)
		}
	}
	other := &store.DesiredService{Name: "x", AppID: "x", ProjectID: "q", Domains: []string{"x.example.com"}}
	if _, err := AppRefValue(consumer, other, "url", nil); err == nil {
		t.Error("another project must be refused")
	}
	other.ProjectID = "p"
	if _, err := AppRefValue(consumer, other, "internal_url", nil); err == nil {
		t.Error("another network has no internal address")
	}
	other.Domains = nil
	if _, err := AppRefValue(consumer, other, "url", nil); err == nil {
		t.Error("no domain must be an error, not an empty url")
	}
}
