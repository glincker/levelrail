package localenv

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestPullRemovesContainerOnLoadFailureAndHidesPassword(t *testing.T) {
	var calls []string
	docker := func(_ context.Context, _ []string, stdin io.Reader, args ...string) (string, error) {
		calls = append(calls, strings.Join(args, " "))
		if stdin != nil {
			return "", errors.New("boom")
		}
		return "", nil
	}
	_, err := Pull(context.Background(), docker, PullRequest{Name: "shop", Engine: "postgres", Version: "16",
		Dump: strings.NewReader("select 1;"), ReadyTimeout: time.Second, ReadyPoll: time.Millisecond})
	if err == nil {
		t.Fatal("want an error")
	}
	all := strings.Join(calls, "\n")
	if !strings.Contains(all, "rm --force") || strings.Contains(all, "POSTGRES_PASSWORD=") {
		t.Fatalf("calls:\n%s", all)
	}
}

func TestPullRefusesEncryptedAndUnsupported(t *testing.T) {
	if err := CheckPull("shop", "redis", "7"); err == nil {
		t.Error("redis must be refused")
	}
	_, err := Pull(context.Background(), nil, PullRequest{Name: "shop", Engine: "postgres", Version: "16",
		Dump: strings.NewReader("age-encryption.org/v1\n")})
	if err == nil {
		t.Error("an encrypted dump must be refused")
	}
}

// docker run can be interrupted after it created the container.
func TestPullRemovesContainerWhenStartIsInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	removed := false
	docker := func(ctx context.Context, _ []string, _ io.Reader, args ...string) (string, error) {
		if args[0] == "run" {
			cancel()
			return "", ctx.Err()
		}
		removed = args[0] == "rm" && ctx.Err() == nil
		return "", nil
	}
	_, err := Pull(ctx, docker, PullRequest{Name: "shop", Engine: "postgres", Version: "16", Dump: strings.NewReader("select 1;")})
	if err == nil || !removed {
		t.Fatalf("err = %v, container removed = %v", err, removed)
	}
}
