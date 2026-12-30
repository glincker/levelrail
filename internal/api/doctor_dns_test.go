package api

import (
	"context"
	"errors"
	"testing"
)

func TestDoctorCheckResolver(t *testing.T) {
	cases := []struct {
		name   string
		broken func(host string) bool
		want   string
	}{
		{"healthy", func(string) bool { return false }, doctorStatusOK},
		{"one name", func(h string) bool { return h == "ghcr.io" }, doctorStatusWarn},
		{"resolver down", func(string) bool { return true }, doctorStatusFail},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := &Router{doctorLookupHost: func(_ context.Context, host string) ([]string, error) {
				if tc.broken(host) {
					return nil, errors.New("no such host")
				}
				return []string{"192.0.2.1"}, nil
			}}
			got := rt.doctorCheckResolver(context.Background())
			if got.Status != tc.want || (tc.want != doctorStatusOK && got.Fix == "") {
				t.Fatalf("got %+v, want status %s", got, tc.want)
			}
		})
	}
}
