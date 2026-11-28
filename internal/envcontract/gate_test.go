package envcontract

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestGateModes(t *testing.T) {
	const val = "super-secret-value"
	for _, tc := range []struct {
		mode        string
		wantErr     bool
		wantRecords int
	}{{ModeOff, false, 0}, {ModeWarn, false, 1}, {ModeBlock, true, 1}} {
		records := 0
		g := Gate{
			Rules: func(context.Context, string) ([]Rule, error) {
				return []Rule{{Key: "PORT", Required: true, Format: "port"}, {Key: "GONE", Required: true}}, nil
			},
			Base:   func(context.Context, string) (Env, error) { return Env{"PORT": PlainEntry(val)}, nil },
			Mode:   func(context.Context) string { return tc.mode },
			Record: func(context.Context, string, string, []Violation) { records++ },
		}
		err := g.Check(context.Background(), "web", "att", nil)
		var be *BlockedError
		if tc.wantErr != errors.As(err, &be) || records != tc.wantRecords {
			t.Fatalf("%s: err=%v records=%d", tc.mode, err, records)
		}
		if be != nil && (strings.Contains(err.Error(), val) || !strings.Contains(err.Error(), "GONE") || !strings.Contains(err.Error(), "PORT")) {
			t.Fatalf("%s: message %q must name keys and no value", tc.mode, err)
		}
	}
}

func TestGateOverlayFixesViolation(t *testing.T) {
	g := Gate{
		Rules: func(context.Context, string) ([]Rule, error) { return []Rule{{Key: "A", Required: true}}, nil },
		Base:  func(context.Context, string) (Env, error) { return nil, errors.New("no app yet") },
		Mode:  func(context.Context) string { return ModeBlock },
	}
	if err := g.Check(context.Background(), "web", "", Env{"A": PlainEntry("x")}); err != nil {
		t.Fatalf("overlay should satisfy the contract: %v", err)
	}
}
