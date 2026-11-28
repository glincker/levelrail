package kodriver

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/build"
)

// MinVersion is the oldest ko that has --image-refs, --tarball and --sbom.
const MinVersion = "0.15.0"

const (
	defaultCancelGrace = 10 * time.Second
	probeTimeout       = 15 * time.Second
)

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// ParseVersion extracts major.minor.patch from `ko version` output.
func ParseVersion(out string) ([3]int, error) {
	m := versionRe.FindStringSubmatch(out)
	if m == nil {
		return [3]int{}, fmt.Errorf("ko: no version in %q", out)
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, nil
}

// AtLeast reports whether version output names a release at or above floor.
func AtLeast(out, floor string) (bool, error) {
	got, err := ParseVersion(out)
	if err != nil {
		return false, err
	}
	want, err := ParseVersion(floor)
	if err != nil {
		return false, err
	}
	for i := range got {
		if got[i] != want[i] {
			return got[i] > want[i], nil
		}
	}
	return true, nil
}

// Check runs the binary's version probe and returns its text. A missing binary, a missing Go toolchain or an old ko is an UnusableError with FallbackDriverMissing.
func Check(ctx context.Context, binary string) (string, error) {
	if binary == "" {
		binary = "ko"
	}
	missing := func(reason string) error {
		return &UnusableError{Kind: build.FallbackDriverMissing, Reason: reason}
	}
	if _, err := goOnPath(); err != nil {
		return "", missing("the go toolchain is not on PATH, ko compiles with it")
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := runCapture(ctx, binary, []string{"version"})
	if err != nil {
		return "", missing(fmt.Sprintf("the ko binary is not usable: %v", err))
	}
	ok, err := AtLeast(out, MinVersion)
	if err != nil {
		return out, missing(err.Error())
	}
	if !ok {
		return out, missing(fmt.Sprintf("ko is older than %s: %s", MinVersion, out))
	}
	return out, nil
}
