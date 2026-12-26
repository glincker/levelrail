package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintForwardSteps(t *testing.T) {
	var out bytes.Buffer
	printForwardSteps(&out, "lr", apiclient.IngressForwarding{Rows: []apiclient.ForwardingRow{
		{Name: "web", Protocol: "TCP", ExternalPort: 80, InternalAddress: "192.168.1.10", InternalPort: 80},
	}})
	got := out.String()
	at := 0
	for _, want := range []string{"1. Open", "2. Find", "3. Add", "web: TCP 80 -> 192.168.1.10:80", "4. Save", "lr domains reach check"} {
		i := strings.Index(got[at:], want)
		if i < 0 {
			t.Fatalf("missing or out of order %q in %q", want, got)
		}
		at += i
	}
}
