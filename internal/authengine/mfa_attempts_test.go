package authengine_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/authengine"
)

const mfaBudget = 5

// Parallel wrong guesses must not be compared beyond the per-user failure budget.
func TestMFAParallelWrongGuessesStayWithinBudget(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		recovery string
	}{
		{"totp", "000000", ""},
		{"recovery code", "", "AAAA-BBBB-CCCC-DDDD"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			env := newMFAForTest(t)
			const n = 50
			var wg sync.WaitGroup
			errs := make([]error, n)
			start := make(chan struct{})
			for i := range n {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					errs[i] = env.CheckSecondFactor(ctx, "user_aaaa", tc.code, tc.recovery, "ua", "203.0.113.5")
				}()
			}
			close(start)
			wg.Wait()
			evaluated, locked := 0, 0
			for _, err := range errs {
				var le *authengine.LockedError
				switch {
				case errors.Is(err, authengine.ErrInvalidCode):
					evaluated++
				case errors.As(err, &le):
					locked++
				default:
					t.Fatalf("unexpected result: %v", err)
				}
			}
			if evaluated > mfaBudget || evaluated+locked != n {
				t.Fatalf("evaluated %d wrong guesses, locked %d, want at most %d evaluated", evaluated, locked, mfaBudget)
			}
			err := env.CheckSecondFactor(ctx, "user_aaaa", codeAt(t, env.secretA, time.Now()), "", "ua", "203.0.113.5")
			var le *authengine.LockedError
			if !errors.As(err, &le) {
				t.Fatalf("right code after the burst: err = %v, want LockedError", err)
			}
		})
	}
}

func TestMFASequentialFailuresThenRightCode(t *testing.T) {
	ctx := context.Background()
	env := newMFAForTest(t)
	for i := 0; i < mfaBudget-1; i++ {
		if err := env.CheckSecondFactor(ctx, "user_aaaa", "000000", "", "ua", "203.0.113.5"); !errors.Is(err, authengine.ErrInvalidCode) {
			t.Fatalf("bad attempt %d: err = %v", i, err)
		}
	}
	if err := env.CheckSecondFactor(ctx, "user_aaaa", codeAt(t, env.secretA, time.Now()), "", "ua", "203.0.113.5"); err != nil {
		t.Fatalf("right code below the budget: %v", err)
	}
}

func TestMFAConfiguredFailureLimitApplies(t *testing.T) {
	ctx := context.Background()
	env := newMFAForTestWith(t, authengine.MFAConfig{DashboardURL: "https://levelrail.test", MaxFailures: 3})
	for i := 0; i < 3; i++ {
		if err := env.CheckSecondFactor(ctx, "user_aaaa", "000000", "", "ua", "203.0.113.5"); !errors.Is(err, authengine.ErrInvalidCode) {
			t.Fatalf("bad attempt %d: err = %v", i, err)
		}
	}
	err := env.CheckSecondFactor(ctx, "user_aaaa", codeAt(t, env.secretA, time.Now()), "", "ua", "203.0.113.5")
	var le *authengine.LockedError
	if !errors.As(err, &le) {
		t.Fatalf("after the configured limit: err = %v, want LockedError", err)
	}
}

// The code that confirmed enrollment must not pass a second-factor check again.
func TestMFAEnrollmentCodeCannotBeReplayed(t *testing.T) {
	ctx := context.Background()
	env := newMFAForTest(t)
	m := env.MFA
	enr, err := m.TOTPBegin(ctx, "user_bbbb", "dev@example.test")
	if err != nil {
		t.Fatalf("TOTPBegin: %v", err)
	}
	code := codeAt(t, enr.Secret, time.Now())
	if _, err := m.TOTPFinish(ctx, "user_bbbb", code); err != nil {
		t.Fatalf("TOTPFinish: %v", err)
	}
	if err := m.CheckSecondFactor(ctx, "user_bbbb", code, "", "ua", "203.0.113.5"); !errors.Is(err, authengine.ErrInvalidCode) {
		t.Fatalf("enrollment code reused: err = %v, want ErrInvalidCode", err)
	}
}
