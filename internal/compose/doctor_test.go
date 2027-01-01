package compose

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestDoctorFindings(t *testing.T) {
	const web = "services:\n  web:\n    image: nginx\n"
	tests := []struct {
		name string
		yaml string
		want []string // code:blocking
	}{
		{"clean", web + "    volumes: [\"data:/data\"]\n    deploy: {replicas: 2}\n    security_opt: [no-new-privileges]\nvolumes: {data: {}}\n", nil},
		{"no services", "services: {}\n", []string{"no_services:true"}},
		{"build", "services:\n  web:\n    build: .\n", []string{"build:true"}},
		{"missing image", "services:\n  web:\n    ports: [\"80:80\"]\n", []string{"missing_image:true"}},
		{"bind mount", web + "    volumes: [\"/srv/site:/site\"]\n", []string{"bind_mount:false"}},
		{"protected bind mount", web + "    volumes: [\"/etc:/host\"]\n", []string{"bind_mount:true"}},
		{"relative bind mount", web + "    volumes: [\"./site:/site\"]\n", []string{"bind_mount:true"}},
		{"long bind mount", web + "    volumes: [{type: bind, source: /srv/a, target: /a}]\n", []string{"bind_mount:false"}},
		{"unnamed volume", web + "    volumes: [/data]\n", []string{"unnamed_volume:true"}},
		{"long unnamed volume", web + "    volumes: [{type: volume, target: /a}]\n", []string{"unnamed_volume:true"}},
		{"deploy keys", web + "    deploy: {mode: global, placement: {}}\n", []string{"unsupported_deploy:true", "unsupported_deploy:true"}},
		{"docker socket", web + "    volumes: [\"/var/run/docker.sock:/var/run/docker.sock\"]\n", []string{"host_access:true"}},
		{"privileged", web + "    privileged: true\n", []string{"host_access:true"}},
		{"host network", web + "    network_mode: host\n", []string{"host_access:true"}},
		{"namespaces and caps", web + "    pid: host\n    cap_add: [SYS_ADMIN]\n", []string{"host_access:true", "host_access:true"}},
		{"devices security volumes_from", web + "    devices: [/dev/dri]\n    security_opt: [seccomp=unconfined]\n    volumes_from: [db]\n", []string{"host_access:true", "host_access:true", "host_access:true"}},
		{"merged anchor", "x-a: &a {privileged: true}\nservices:\n  web:\n    <<: *a\n    image: nginx\n", []string{"host_access:true"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := Diagnose([]byte(tt.yaml))
			if err != nil {
				t.Fatalf("Diagnose: %v", err)
			}
			var got []string
			for _, f := range r.Findings {
				got = append(got, fmt.Sprintf("%s:%t", f.Code, f.Blocking))
				if f.Code == CodeHostAccess {
					for _, fix := range f.Fixes {
						if !strings.HasPrefix(fix.ID, "remove_") {
							t.Errorf("host access offers %q, only removal is allowed", fix.ID)
						}
					}
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("findings = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDoctorNeverQuotesEnvValues(t *testing.T) {
	const secret = "hunter2-value"
	r, err := Diagnose([]byte("services:\n  web:\n    environment: {PASSWORD: " + secret + "}\n    network_mode: " + secret + "\n    security_opt: [" + secret + "]\n"))
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}
	if len(r.Findings) == 0 || strings.Contains(fmt.Sprint(r), secret) {
		t.Errorf("findings empty or quote the value: %d findings", len(r.Findings))
	}
	if _, err := Diagnose([]byte("services: " + secret + "\n")); err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Errorf("want an error that does not quote the input, got %v", err)
	}
}
