package buildahdriver

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// MinVersion is the oldest Buildah that has the `build` command (an alias of `bud`).
const MinVersion = "1.24.0"

const (
	defaultCancelGrace = 10 * time.Second
	probeTimeout       = 15 * time.Second
)

var versionRe = regexp.MustCompile(`(\d+)\.(\d+)\.(\d+)`)

// ParseVersion extracts major.minor.patch from `buildah --version` output.
func ParseVersion(out string) ([3]int, error) {
	m := versionRe.FindStringSubmatch(out)
	if m == nil {
		return [3]int{}, fmt.Errorf("buildah: no version in %q", out)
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

// Check runs the binary's version probe and returns its text, or an error when it is missing or older than MinVersion.
func Check(ctx context.Context, binary string) (string, error) {
	if binary == "" {
		binary = "buildah"
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := runCapture(ctx, binary, []string{"--version"})
	if err != nil {
		return "", fmt.Errorf("buildah is not usable: %w", err)
	}
	ok, err := AtLeast(out, MinVersion)
	if err != nil {
		return out, err
	}
	if !ok {
		return out, fmt.Errorf("buildah is older than %s: %s", MinVersion, out)
	}
	return out, nil
}

func probePlatform(ctx context.Context, binary string) ([]string, error) {
	if _, err := Check(ctx, binary); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := runCapture(ctx, binary, []string{"info"})
	if err != nil {
		return nil, fmt.Errorf("buildah info: %w", err)
	}
	var info struct {
		Host struct {
			OS   string `json:"os"`
			Arch string `json:"arch"`
		} `json:"host"`
	}
	if err := json.Unmarshal([]byte(out), &info); err != nil {
		return nil, fmt.Errorf("buildah info: %w", err)
	}
	if info.Host.OS == "" || info.Host.Arch == "" {
		return []string{}, nil
	}
	return []string{info.Host.OS + "/" + info.Host.Arch}, nil
}
