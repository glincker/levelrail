package spec

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestRuntimeOptionsValidate(t *testing.T) {
	one := 1
	big := 99999
	cases := []struct {
		name    string
		r       RuntimeOptions
		wantErr string
	}{
		{name: "empty ok"},
		{name: "all ok", r: RuntimeOptions{ShmSize: "256m", Tmpfs: []string{"/run:size=64m,mode=1777"}, Ulimits: map[string]Ulimit{"nofile": {Soft: 1024, Hard: 65536}}, StopTimeout: &one, ExtraHosts: []string{"db.local:10.0.0.5"}, DNS: []string{"1.1.1.1"}, Sysctls: map[string]string{"net.core.somaxconn": "1024"}, CapDrop: []string{"NET_RAW"}, PidsLimit: 512}},
		{name: "tmpfs needs size", r: RuntimeOptions{Tmpfs: []string{"/run"}}, wantErr: "runtime.tmpfs[0]"},
		{name: "tmpfs under proc", r: RuntimeOptions{Tmpfs: []string{"/proc/x:size=1m"}}, wantErr: "runtime.tmpfs[0]"},
		{name: "tmpfs suid option", r: RuntimeOptions{Tmpfs: []string{"/run:size=1m,suid"}}, wantErr: "option not allowed"},
		{name: "ulimit unknown", r: RuntimeOptions{Ulimits: map[string]Ulimit{"rtprio": {Soft: 1, Hard: 1}}}, wantErr: "runtime.ulimits.rtprio"},
		{name: "ulimit soft over hard", r: RuntimeOptions{Ulimits: map[string]Ulimit{"nofile": {Soft: 9, Hard: 1}}}, wantErr: "soft cannot exceed hard"},
		{name: "host-gateway", r: RuntimeOptions{ExtraHosts: []string{"h:host-gateway"}}, wantErr: "host-gateway"},
		{name: "dns not ip", r: RuntimeOptions{DNS: []string{"example.com"}}, wantErr: "runtime.dns[0]"},
		{name: "sysctl kernel wide", r: RuntimeOptions{Sysctls: map[string]string{"kernel.core_pattern": "|/x"}}, wantErr: "runtime.sysctls.kernel.core_pattern"},
		{name: "sysctl ip_forward", r: RuntimeOptions{Sysctls: map[string]string{"net.ipv4.ip_forward": "1"}}, wantErr: "not in the allowed list"},
		{name: "cap unknown", r: RuntimeOptions{CapDrop: []string{"BOGUS"}}, wantErr: "runtime.cap_drop[0]"},
		{name: "pids too big", r: RuntimeOptions{PidsLimit: big * 100}, wantErr: "runtime.pids_limit"},
		{name: "shm too big", r: RuntimeOptions{ShmSize: "999g"}, wantErr: "runtime.shm_size"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.r.Validate()
			if (err != nil) != (tc.wantErr != "") || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("Validate() = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestParseRuntimeBlockAndRefusedKeys(t *testing.T) {
	doc := "version: 1\nservices:\n  web:\n    build: {type: image, image: nginx:1}\n    port: 80\n    runtime:\n      init: true\n      ulimits:\n        nofile: 4096\n      tmpfs: [\"/run:size=16m\"]\n"
	s, err := Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if rt := s.Services["web"].Runtime; rt == nil || rt.Init == nil || rt.Ulimits["nofile"].Hard != 4096 {
		t.Fatalf("runtime not parsed: %+v", rt)
	}
	for _, key := range []string{"privileged: true", "devices: [/dev/fuse]", "security_opt: [seccomp=unconfined]", "network_mode: host", "pid: host"} {
		_, err := Parse([]byte(strings.Replace(doc, "      init: true\n", "      "+key+"\n", 1)))
		name := strings.SplitN(key, ":", 2)[0]
		if err == nil || !strings.Contains(err.Error(), "runtime."+name+" is not allowed") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

func TestParseRuntimeCapAddValidated(t *testing.T) {
	t.Cleanup(func() { SetRuntimeLimitSource(nil) })
	doc := "version: 1\nservices:\n  web:\n    build: {type: image, image: nginx:1}\n    port: 80\n    runtime:\n      cap_add: [%s]\n"
	SetRuntimeLimitSource(func(_ string) (int, bool) { return 1, true })
	if _, err := Parse([]byte(fmt.Sprintf(doc, "SYS_ADMIN"))); err == nil || !strings.Contains(err.Error(), "SYS_ADMIN is never allowed") {
		t.Fatalf("SYS_ADMIN: err = %v", err)
	}
	if _, err := Parse([]byte(fmt.Sprintf(doc, "NET_RAW"))); err != nil {
		t.Fatalf("allowed cap with the gate on: %v", err)
	}
	SetRuntimeLimitSource(func(_ string) (int, bool) { return 0, true })
	if _, err := Parse([]byte(fmt.Sprintf(doc, "NET_RAW"))); err == nil {
		t.Fatal("allowed cap must be refused with the gate off")
	}
}

func TestRuntimeZoneRejected(t *testing.T) {
	if err := (&RuntimeOptions{DNS: []string{"fe80::1%eth0\nx"}}).Validate(); err == nil {
		t.Fatal("zone accepted in dns")
	}
	if err := (&RuntimeOptions{ExtraHosts: []string{"h:fe80::1%eth0"}}).Validate(); err == nil {
		t.Fatal("zone accepted in extra_hosts")
	}
}

func TestRuntimeCapAddRefusals(t *testing.T) {
	t.Cleanup(func() { SetRuntimeLimitSource(nil) })
	SetRuntimeLimitSource(func(_ string) (int, bool) { return 1, true })
	for _, c := range []string{"SYS_ADMIN", "NET_ADMIN", "SYS_PTRACE", "SYS_MODULE", "SYS_RAWIO", "SYS_BOOT", "ALL", "CAP_SYS_ADMIN", "DAC_READ_SEARCH", " SYS_ADMIN ", "sys_admin", "-ALL", "CAP_CAP_SYS_ADMIN", "NET_RAW\u200b", "\u212aILL", "NET_RAW,SYS_ADMIN"} {
		err := (&RuntimeOptions{CapAdd: []string{c}}).Validate()
		var ce *CapAddError
		if !errors.As(err, &ce) || ce.Gated {
			t.Fatalf("%s: want refusal, got %v", c, err)
		}
	}
	if err := (&RuntimeOptions{CapAdd: []string{"net_raw", "SYS_CHROOT"}}).Validate(); err != nil {
		t.Fatalf("allowed caps refused: %v", err)
	}
}

func TestRuntimeCapAddAndNnpGatedByDefault(t *testing.T) {
	t.Cleanup(func() { SetRuntimeLimitSource(nil) })
	SetRuntimeLimitSource(nil)
	f, tr := false, true
	var ce *CapAddError
	if err := (&RuntimeOptions{CapAdd: []string{"NET_RAW"}}).Validate(); !errors.As(err, &ce) || !ce.Gated {
		t.Fatalf("cap_add must be gated off by default, got %v", err)
	}
	if err := (&RuntimeOptions{NoNewPrivileges: &f}).Validate(); err == nil {
		t.Fatal("no_new_privileges false must be gated off by default")
	}
	if err := (&RuntimeOptions{NoNewPrivileges: &tr}).Validate(); err != nil {
		t.Fatalf("tightening must always pass: %v", err)
	}
	if k := (&RuntimeOptions{}).IdentityKey(); k != "" {
		t.Fatalf("unset options must keep an empty identity key, got %q", k)
	}
}

func TestRuntimePidsLimitClamped(t *testing.T) {
	if err := (&RuntimeOptions{PidsLimit: defaultRuntimePidsMax + 1}).Validate(); err == nil {
		t.Fatal("pids_limit above the ceiling must be refused")
	}
}

func TestRuntimeCapAddSettingZeroOverridesEnvSeed(t *testing.T) {
	t.Setenv("APP_RUNTIME_CAP_ADD_ENABLED", "1")
	t.Cleanup(func() { SetRuntimeLimitSource(nil) })
	SetRuntimeLimitSource(func(_ string) (int, bool) { return 0, true })
	if err := (&RuntimeOptions{CapAdd: []string{"NET_RAW"}}).Validate(); err == nil {
		t.Fatal("a saved 0 must refuse cap_add even with the env seed at 1")
	}
}
