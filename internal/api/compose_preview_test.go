package api

import (
	"strings"
	"testing"
)

func TestPreviewComposeFindings(t *testing.T) {
	t.Parallel()
	body := "services:\n  web:\n    build: .\n    environment:\n      TOKEN: hunter2\n  db:\n    image: x\n    volumes: [\"/srv/data:/data\"]\n  side:\n    image: y\n    privileged: true\n    profiles: [extra]\n"
	got := previewCompose([]byte(body), nil, false)

	codes := map[string]string{}
	for _, f := range got.Findings {
		codes[f.Service] = f.Code
		if len(f.Fixes) == 0 {
			t.Errorf("finding %+v has no fix", f)
		}
		if strings.Contains(f.Message, "hunter2") {
			t.Errorf("finding message quotes an env value: %q", f.Message)
		}
		for _, w := range got.Warnings {
			if strings.Contains(w, f.Message) {
				t.Errorf("warning repeats a finding: %q", w)
			}
		}
	}
	if codes["web"] != "build" || codes["db"] != "bind_mount" {
		t.Errorf("findings = %+v", got.Findings)
	}
}
