package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestCheckStartDisk(t *testing.T) {
	for _, c := range []struct {
		name          string
		gib           int64
		readErr       error
		allow         bool
		refuse, warns bool
	}{
		{"fine", 100, nil, false, false, false},
		{"low", 5, nil, false, false, true},
		{"very low", 1, nil, false, true, false},
		{"very low allowed", 1, nil, true, false, true},
		{"unreadable", 0, errors.New("no"), false, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _ := testVM(t)
			e.freeDisk = func(string) (int64, error) { return c.gib * bytesPerGiB, c.readErr }
			var w bytes.Buffer
			err := e.checkStartDisk(c.allow, &w, vmEnvMap(nil))
			if (err != nil) != c.refuse || strings.Contains(w.String(), "warning") != c.warns {
				t.Fatalf("err %v output %q", err, w.String())
			}
		})
	}
}
