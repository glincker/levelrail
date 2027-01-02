package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintSqueezeLimit(t *testing.T) {
	var out bytes.Buffer
	printSqueezeLimit(&out, apiclient.SqueezeLimit{App: "web", MemoryBytes: 1 << 28, AppliedLive: true})
	for _, want := range []string{"web memory limit: none -> ", "takes effect now"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output = %q, want %q", out.String(), want)
		}
	}
}
