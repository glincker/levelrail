package diagnose

import "testing"

func TestApplyMissingMount(t *testing.T) {
	cases := []struct {
		name    string
		log     string
		mounted []string
		want    bool
	}{
		{"entrypoint under /config", "cat: /config/app.yml: No such file or directory", nil, true},
		{"busybox open", "sh: can't open '/config/run': No such file or directory", nil, true},
		{"permission", "open /data/db: permission denied", nil, true},
		{"volume there", "cat: /config/app.yml: No such file or directory", []string{"/config"}, false},
		{"start command", "exec /entry.sh: no such file or directory", nil, false},
		{"image path", "cat: /usr/share/x: No such file or directory", nil, false},
	}
	for _, c := range cases {
		in := Input{RecentLogLines: []string{c.log, "readiness probe failed"}}
		res, ok := ApplyMissingMount(Diagnose(in), in, c.mounted)
		if ok != c.want {
			t.Errorf("%s: applied = %v, want %v", c.name, ok, c.want)
			continue
		}
		if !ok {
			continue
		}
		if res.Causes[0].Code != CauseMissingMount {
			t.Errorf("%s: top cause = %s", c.name, res.Causes[0].Code)
		}
		for _, cause := range res.Causes {
			if cause.Code == CauseHealthcheckFail {
				t.Errorf("%s: health check cause kept", c.name)
			}
		}
	}
}
