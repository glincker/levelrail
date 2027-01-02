package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintPlatformReceiptNotMeasured(t *testing.T) {
	var out bytes.Buffer
	printPlatformReceipt(&out, apiclient.PlatformReceipt{
		AutoRollbacks:        apiclient.ReceiptCount{Status: apiclient.ReceiptAtLeast, Count: 2},
		RequestsServedOnWake: apiclient.ReceiptCount{Status: apiclient.ReceiptNotMeasured},
	})
	for _, want := range []string{"at least 2", "not measured"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}
