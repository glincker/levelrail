package plugin

import (
	"context"
	"errors"
	"testing"
)

func TestMirrorURL(t *testing.T) {
	const base = "https://art.example.com/generic/"
	got, ok := MirrorURL(base, "https://github.com/o/r/plugin.json")
	if !ok || got != "https://art.example.com/generic/github.com/o/r/plugin.json" {
		t.Fatalf("got %q %v", got, ok)
	}
	for _, c := range [][2]string{
		{"", "https://github.com/a"},
		{"http://art.example.com", "https://github.com/a"},
		{base, "http://github.com/a"},
		{base, "https://u:p@github.com/a"},
		{base, "https://github.com/a?token=x"},
		{base, "https://art.example.com/a"},
	} {
		if alt, ok := MirrorURL(c[0], c[1]); ok {
			t.Fatalf("MirrorURL(%q, %q) = %q, want none", c[0], c[1], alt)
		}
	}
}

func TestMirroredFallsBackAndKeepsOriginError(t *testing.T) {
	down := errors.New("blocked")
	var calls []string
	fetch := Mirrored(func(context.Context) string { return "https://m.example.com" }, func(_ context.Context, u string, _ int64) ([]byte, error) {
		calls = append(calls, u)
		if len(calls) == 1 {
			return nil, ErrSourceNotFound
		}
		return nil, down
	})
	if _, err := fetch(context.Background(), "https://github.com/a.sig", 1); !errors.Is(err, down) || errors.Is(err, ErrSourceNotFound) {
		t.Fatalf("err = %v", err)
	}
	if len(calls) != 2 || calls[0] != "https://m.example.com/github.com/a.sig" || calls[1] != "https://github.com/a.sig" {
		t.Fatalf("calls = %v", calls)
	}
}
