package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintRestoreProofNeverShowsAMissingFigureAsZero(t *testing.T) {
	var out bytes.Buffer
	printRestoreProof(&out, apiclient.RestoreProofTiming{
		Resources: []apiclient.RestoreProofResourceTiming{{
			RestoreProofResource: apiclient.RestoreProofResource{Kind: "volume", Name: "data", State: "never"},
		}},
	}, time.Now())
	got := out.String()
	if !strings.Contains(got, "app restore time: not measured") || !strings.Contains(got, "app data window: not measured") {
		t.Fatalf("output = %s", got)
	}
}
