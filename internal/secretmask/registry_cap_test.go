package secretmask_test

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/secretmask"
)

func TestCapCountsPrimariesOnlyAndKeepsEarlierOnes(t *testing.T) {
	t.Setenv("APP_SECRETMASK_MAX_VALUES", "50")
	r := secretmask.New()
	for i := 0; i < 80; i++ {
		r.Add(fmt.Sprintf("primary-secret-%04d", i))
	}
	if r.Len() != 50 {
		t.Fatalf("Len = %d, want 50 primaries (encoded forms must not count)", r.Len())
	}
	first := "primary-secret-0000"
	if strings.Contains(r.Mask("x "+first), first) {
		t.Fatal("an early primary was evicted or never masked")
	}
	if strings.Contains(r.Mask("x cHJpbWFyeS1zZWNyZXQtMDAwMA=="), "cHJpbWFyeS1zZWNyZXQtMDAwMA") {
		t.Fatal("encoded form of an early primary is not masked")
	}
}

func TestOwnerQuotaNeverDropsAnotherOwnersValue(t *testing.T) {
	t.Setenv("APP_SECRETMASK_MAX_VALUES_PER_OWNER", "3")
	r := secretmask.New()
	for i := 0; i < 10; i++ {
		r.AddNamed("noisy", "K", fmt.Sprintf("noisy-secret-%04d", i))
	}
	r.AddNamed("quiet", "K", "quiet-secret-value")
	if got := r.Mask("quiet-secret-value noisy-secret-0009"); strings.Contains(got, "secret") {
		t.Fatalf("new values not masked: %q", got)
	}
	if r.Len() != 4 {
		t.Fatalf("Len = %d, want the noisy owner's 3 plus 1", r.Len())
	}
}

func TestOwnerQuotaWarnsOncePerOwner(t *testing.T) {
	t.Setenv("APP_SECRETMASK_MAX_VALUES_PER_OWNER", "2")
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	r := secretmask.New()
	for i := range 8 {
		r.AddOwned("minted:a", fmt.Sprintf("minted-a-secret-%04d", i))
		r.AddOwned("minted:b", fmt.Sprintf("minted-b-secret-%04d", i))
	}
	if got := strings.Count(buf.String(), "owner quota reached"); got != 2 {
		t.Fatalf("warnings = %d, want one per owner:\n%s", got, buf.String())
	}
}

func TestMaskSingleLineOfMultiLineSecret(t *testing.T) {
	r := secretmask.New()
	r.Add("-----BEGIN TEST KEY-----\nfirstbodyline0001\nmiddlebodyline0002\n-----END TEST KEY-----\n")
	if got := r.Mask("log: middlebodyline0002"); got != "log: "+secretmask.Marker {
		t.Fatalf("middle line = %q", got)
	}
	if got := r.Mask("-----BEGIN TEST KEY-----"); got != "-----BEGIN TEST KEY-----" {
		t.Fatalf("marker line was masked: %q", got)
	}
}

func TestMaskLinesOnlyOfCredentialValues(t *testing.T) {
	r := secretmask.New()
	r.Add("{\n  \"client_secret\": \"json-body-value\"\n}")
	r.Add("plain-first-line\nplain-second-line")
	if got := r.Mask(`"client_secret": "json-body-value"`); got != `"client_secret": "`+secretmask.Marker+`"` {
		t.Fatalf("json line = %q", got)
	}
	if got := r.Mask("plain-first-line"); got != "plain-first-line" {
		t.Fatalf("lone line of a plain value = %q", got)
	}
}

func TestAddAndMaskConcurrently(t *testing.T) {
	r := secretmask.New()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				r.Add(fmt.Sprintf("goroutine-%d-secret-%04d", g, i))
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = r.Mask("line goroutine-1-secret-0001 end")
			}
		}()
	}
	wg.Wait()
	if strings.Contains(r.Mask("goroutine-3-secret-0199"), "goroutine-3") {
		t.Fatal("value added concurrently is not masked afterwards")
	}
}
