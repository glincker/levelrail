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
		Base:  func(context.Context, string) (Env, error) { return nil, nil },
		Mode:  func(context.Context) string { return ModeBlock },
	}
	if err := g.Check(context.Background(), "web", "", Env{"A": PlainEntry("x")}); err != nil {
		t.Fatalf("overlay should satisfy the contract: %v", err)
	}
}

func TestGateLookupFailureFailsClosedOnlyInBlock(t *testing.T) {
	failing := errors.New("db down")
	for _, tc := range []struct {
		name string
		g    Gate
	}{
		{"rules", Gate{Rules: func(context.Context, string) ([]Rule, error) { return nil, failing }}},
		{"base", Gate{
			Rules: func(context.Context, string) ([]Rule, error) { return []Rule{{Key: "A", Required: true}}, nil },
			Base:  func(context.Context, string) (Env, error) { return nil, failing },
		}},
	} {
		tc.g.Mode = func(context.Context) string { return ModeBlock }
		err := tc.g.Check(context.Background(), "web", "", Env{})
		var le *LookupError
		if !errors.As(err, &le) || strings.Contains(err.Error(), "db down") {
			t.Fatalf("%s block: want clean LookupError, got %v", tc.name, err)
		}
		tc.g.Mode = func(context.Context) string { return ModeWarn }
		if err := tc.g.Check(context.Background(), "web", "", Env{}); err != nil {
			t.Fatalf("%s warn must not block: %v", tc.name, err)
		}
	}
}

func TestPresenceOnlyDropsShapeKinds(t *testing.T) {
	got := PresenceOnly([]Violation{{Key: "A", Kind: KindMissing}, {Key: "B", Kind: KindMalformed}, {Key: "C", Kind: KindEmpty}, {Key: "D", Kind: KindNotSecretButSensitive}})
	if len(got) != 2 || got[0].Key != "A" || got[1].Key != "C" {
		t.Fatalf("got %+v", got)
	}
}
