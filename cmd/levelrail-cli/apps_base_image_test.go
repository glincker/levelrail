package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestPrintBaseImageHuman(t *testing.T) {
	at := time.Now()
	var out bytes.Buffer
	printBaseImageHuman(&out, "lr", "web", apiclient.BaseImageStatus{
		CheckEnabled: true, Recorded: true, UpdateAvailable: true,
		Images:  []apiclient.BaseImage{{Ref: "alpine:3.20", Updated: true, CheckedAt: &at}},
		Rebuild: apiclient.BaseImageRebuild{Available: true},
	})
	got := out.String()
	for _, want := range []string{"base image updated", "lr apps base-image rebuild web"} {
		if !strings.Contains(got, want) {
			t.Errorf("output %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "security fix") {
		t.Errorf("claimed a security fix without scan data: %q", got)
	}
}
