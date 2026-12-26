package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintPrivateAccess_NoLinkPrintsNext(t *testing.T) {
	var out bytes.Buffer
	printPrivateAccess(&out, "lr", apiclient.PrivateAccessResource{})
	if !strings.Contains(out.String(), "next: lr tailscale connect --auth-key-stdin\n") {
		t.Errorf("output = %q", out.String())
	}
}
