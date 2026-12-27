package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestWarnTemplateHardware(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `[{"node_id":"","name":"local","is_local":true},{"node_id":"n2","name":"rig","present":true,"gpu_count":1}]`)
	}))
	defer srv.Close()
	client := apiclient.NewClient(srv.URL, "tok")
	detail := apiclient.ServiceTemplateDetail{Requirements: apiclient.TemplateRequirements{Findings: []apiclient.TemplateFinding{{Code: "devices"}}}}
	for _, tc := range []struct{ node, want string }{
		{"", "nodes with a GPU: rig"},
		{"rig", ""},
		{"gpu=true", ""},
	} {
		var out strings.Builder
		warnTemplateHardware(client, &out, "jelly", detail, tc.node)
		if (tc.want == "") != (out.Len() == 0) || !strings.Contains(out.String(), tc.want) {
			t.Errorf("node %q: %q, want %q", tc.node, out.String(), tc.want)
		}
	}
}
