package shareaccess

import (
	"context"
	"io/fs"
	"testing"
)

func TestCheck(t *testing.T) {
	count := func(n int, err error) Counter {
		return func(context.Context, string) (int, error) { return n, err }
	}
	for _, tc := range []struct {
		name    string
		mac, vm Counter
		want    Outcome
	}{
		{"allowed", count(2, nil), count(2, nil), OK},
		{"really empty", count(0, nil), count(0, nil), OK},
		{"mac refused", count(0, fs.ErrPermission), count(0, nil), MacRefused},
		{"vm refused", count(2, nil), count(0, fs.ErrPermission), VMRefused},
		{"vm sees nothing", count(2, nil), count(0, nil), VMEmpty},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := Check(context.Background(), tc.mac, tc.vm, "/h", "/g"); err != nil || got != tc.want {
				t.Fatalf("got %s, %v", got, err)
			}
		})
	}
}
