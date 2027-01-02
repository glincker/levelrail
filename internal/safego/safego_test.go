package safego

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestRecover_LogsNameAndStack(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	func() {
		defer Recover("probe")
		panic("boom")
	}()
	for _, want := range []string{"worker=probe", "panic=boom", "safego_test.go"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log misses %q: %s", want, buf.String())
		}
	}
}

func TestGo_RunsAndSurvivesPanic(_ *testing.T) {
	done := make(chan struct{})
	Go("probe", func() {
		defer close(done)
		panic("boom")
	})
	<-done
}

func TestRecoverThen_RunsOnlyAfterPanic(t *testing.T) {
	calls := 0
	func() {
		defer RecoverThen("probe", func() { calls++ })
	}()
	if calls != 0 {
		t.Fatalf("ran without a panic: %d", calls)
	}
	func() {
		defer RecoverThen("probe", func() {
			calls++
			panic("again")
		})
		panic("boom")
	}()
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}
