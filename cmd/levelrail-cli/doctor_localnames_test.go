package main

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestLocalNamesCheck(t *testing.T) {
	for name, tc := range map[string]struct {
		out  string
		fail bool
		hang bool
	}{
		"loopback":      {out: "name: x\nipv6_address: ::1\n\nname: x\nip_address: 127.0.0.1\n"},
		"other address": {out: "ip_address: 10.0.0.1\n", fail: true},
		"no answer":     {fail: true},
		"timeout":       {hang: true, fail: true},
	} {
		lookup := func(ctx context.Context, _ string) (string, error) {
			if tc.hang {
				<-ctx.Done()
				return "", ctx.Err()
			}
			return tc.out, nil
		}
		c, failed := localNamesCheck(context.Background(), lookup, "14.2", 20*time.Millisecond)
		if failed != tc.fail || (failed && !strings.Contains(c.Message, "14.2")) {
			t.Errorf("%s: %v %+v", name, failed, c)
		}
	}
}
