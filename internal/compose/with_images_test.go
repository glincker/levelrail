package compose

import (
	"strings"
	"testing"
)

func TestWithImages(t *testing.T) {
	src := `x-app: &app
  build: .
services:
  base:
    build: ./base
  web:
    <<: *app
    ports: ["80"]
  worker:
    <<: *app
  child:
    extends: {service: base}
  db:
    image: postgres:16
`
	out, err := WithImages([]byte(src), map[string]string{"web": "ghcr.io/acme/web:1", "child": "ghcr.io/acme/child:1"})
	if err != nil {
		t.Fatal(err)
	}
	f, perr := Parse(out)
	if perr != nil {
		t.Fatal(perr)
	}
	if f.Services["web"].Image != "ghcr.io/acme/web:1" || f.Services["child"].Image != "ghcr.io/acme/child:1" || f.Services["db"].Image != "postgres:16" {
		t.Fatalf("images = %q, %q, %q", f.Services["web"].Image, f.Services["child"].Image, f.Services["db"].Image)
	}
	if f.Services["web"].Build != nil || f.Services["child"].Build != nil || f.Services["worker"].Build == nil {
		t.Fatal("only the services with an image must stop building")
	}
	if _, err := WithImages([]byte(src), map[string]string{"api": "x:1"}); err == nil || !strings.Contains(err.Error(), "api") {
		t.Fatalf("unknown service err = %v, want it named", err)
	}
	if _, err := WithImages([]byte("::"), map[string]string{"web": "x:1"}); err == nil {
		t.Fatal("a broken file was accepted")
	}
}
