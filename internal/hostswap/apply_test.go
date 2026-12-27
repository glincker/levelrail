package hostswap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSwapApplyLeavesNothingBehind(t *testing.T) {
	const fstabBody = "/dev/sda1 / ext4 defaults 0 1"
	boom := errors.New("boom")
	for _, failAt := range []string{"", "fallocate", "chmod", "mkswap", "swapon", "fstab"} {
		t.Run("fail "+failAt, func(t *testing.T) {
			dir := t.TempDir()
			allowedPrefixes = append(allowedPrefixes, dir+"/")
			t.Cleanup(func() { allowedPrefixes = allowedPrefixes[:2] })
			path, fstab := filepath.Join(dir, "sw"), filepath.Join(dir, "fstab")
			if err := os.WriteFile(fstab, []byte(fstabBody), 0o600); err != nil {
				t.Fatal(err)
			}
			err := applier{
				goos: "linux",
				run: func(_ context.Context, argv ...string) ([]byte, error) {
					if argv[0] == "fallocate" {
						if err := os.WriteFile(path, nil, 0o600); err != nil {
							return nil, err
						}
					}
					if argv[0] == failAt {
						return nil, boom
					}
					return nil, nil
				},
				write: func(f *os.File, line string) error {
					if failAt == "fstab" {
						_, _ = f.WriteString(line[:5])
						return boom
					}
					_, werr := f.WriteString(line)
					return werr
				},
			}.apply(context.Background(), Plan{Path: path, SizeMB: 10}, fstab)
			got, rerr := os.ReadFile(fstab) // #nosec G304 -- test temp file
			if rerr != nil {
				t.Fatal(rerr)
			}
			_, serr := os.Stat(path)
			if failAt == "" {
				if err != nil || serr != nil || string(got) != fstabBody+"\n"+path+" none swap sw 0 0\n" {
					t.Fatalf("err = %v, stat = %v, fstab = %q", err, serr, got)
				}
				return
			}
			if !errors.Is(err, boom) || !os.IsNotExist(serr) || string(got) != fstabBody {
				t.Fatalf("err = %v, stat = %v, fstab = %q", err, serr, got)
			}
		})
	}
}
