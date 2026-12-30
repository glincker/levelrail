package egresstest

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestProber(t *testing.T) {
	down := errors.New("down")
	for _, tc := range []struct {
		name          string
		lookup, mac   error
		vm, vmTimeout bool
		want          Outcome
	}{
		{name: "no name", lookup: down, want: NameNotFound},
		{name: "mac blocked", mac: down, want: MacCannotReach},
		{name: "vm blocked", want: OnlyVMCannot},
		{name: "vm times out", vmTimeout: true, want: OnlyVMCannot},
		{name: "reachable", vm: true, want: BothCan},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := Prober{
				Allowed: func(string, int) bool { return true },
				Lookup:  func(context.Context, string) ([]string, error) { return []string{"10.0.0.1"}, tc.lookup },
				MacDial: func(context.Context, string) error { return tc.mac },
				VMDial: func(ctx context.Context, _ []string) (bool, error) {
					if tc.vmTimeout {
						<-ctx.Done()
						return false, ctx.Err()
					}
					return tc.vm, nil
				},
				Timeout: 50 * time.Millisecond,
			}
			got, err := p.Test(context.Background(), "db.corp", 5432)
			if err != nil || got.Outcome != tc.want {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestProberRefusesUnlisted(t *testing.T) {
	p := Prober{Allowed: func(string, int) bool { return false }}
	if _, err := p.Test(context.Background(), "x", 1); !errors.Is(err, ErrNotListed) {
		t.Fatalf("err = %v", err)
	}
}
