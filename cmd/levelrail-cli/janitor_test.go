package main

import (
	"bytes"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/diskhistory"
)

func TestPrintDaysBought(t *testing.T) {
	until := 40.0
	h := apiclient.DiskHistory{
		Samples:  []diskhistory.Sample{{FreeBytes: 20480}},
		Forecast: apiclient.DiskForecast{DaysUntilFull: &until, BasisDays: 8},
	}
	var out bytes.Buffer
	printDaysBought(&out, h, 2048)
	if got := out.String(); got != "at the current growth this buys about 4 more days\n" {
		t.Fatalf("out = %q", got)
	}
	out.Reset()
	h.Forecast.BasisDays = 3
	printDaysBought(&out, h, 2048)
	if out.Len() != 0 {
		t.Fatalf("short history must print nothing, got %q", out.String())
	}
}
