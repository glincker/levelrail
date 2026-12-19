package localmode

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateListenAddr(t *testing.T) {
	tests := []struct {
		addr    string
		wantErr bool
	}{
		{"127.0.0.1:8080", false},
		{"localhost:8080", false},
		{"[::1]:8080", false},
		{":8080", true},
		{"0.0.0.0:8080", true},
		{"192.168.1.5:80", true},
		{"nonsense", true},
	}
	for _, tc := range tests {
		if err := ValidateListenAddr(tc.addr); (err != nil) != tc.wantErr {
			t.Errorf("ValidateListenAddr(%q) err = %v, wantErr %v", tc.addr, err, tc.wantErr)
		}
	}
}

func TestEnabled(t *testing.T) {
	tests := map[string]bool{"1": true, "true": true, " YES ": true, "0": false, "": false, "no": false}
	for v, want := range tests {
		if got := Enabled(func(string) string { return v }); got != want {
			t.Errorf("Enabled(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestAppURL(t *testing.T) {
	tests := []struct {
		host string
		port int
		want string
	}{
		{"web.localhost", 80, "http://web.localhost"},
		{"web.localhost", 8081, "http://web.localhost:8081"},
	}
	for _, tc := range tests {
		if got := AppURL(tc.host, tc.port); got != tc.want {
			t.Errorf("AppURL(%q, %d) = %q, want %q", tc.host, tc.port, got, tc.want)
		}
	}
}

func TestPlanPorts(t *testing.T) {
	env := func(lowest int, owned []int, states map[int]PortState) PortEnv {
		e := PortEnv{Min: lowest, Scan: 5, Owned: map[int]bool{}, Holder: func(_ context.Context, p int) string {
			if p == 8080 {
				return "ssh"
			}
			return ""
		}, Probe: func(_ context.Context, p int) PortState {
			if s, ok := states[p]; ok {
				return s
			}
			return PortFreeState
		}}
		for _, p := range owned {
			e.Owned[p] = true
		}
		return e
	}
	prefs, err := PortPrefsFromEnv(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		env     PortEnv
		want    Ports
		wantOut Ports
		states  []PortState
		reason  string
		wantErr bool
	}{
		{"all free", env(1, nil, nil), prefs.Want, Ports{Dashboard: 8080, HTTP: 80, HTTPS: 443}, []PortState{"free", "free", "free"}, "is free", false},
		{"holder named, dashboard fallback skips the http fallback", env(1, nil, map[int]PortState{8080: PortInUse, 80: PortInUse}), prefs.Want,
			Ports{Dashboard: 8081, HTTP: 8082, HTTPS: 443}, []PortState{"in_use", "in_use", "free"}, "used by ssh", false},
		{"low ports refused", env(1, nil, map[int]PortState{80: PortDenied, 443: PortDenied}), prefs.Want,
			Ports{Dashboard: 8080, HTTP: 8081, HTTPS: 8443}, []PortState{"free", "denied", "denied"}, "is free", false},
		{"runtime minimum", env(1024, nil, nil), prefs.Want,
			Ports{Dashboard: 8080, HTTP: 8081, HTTPS: 8443}, []PortState{"free", "too_low", "too_low"}, "is free", false},
		{"owned ports can swap", env(1, []int{9000, 9001}, map[int]PortState{9000: PortInUse, 9001: PortInUse}), Ports{Dashboard: 9001, HTTP: 9000, HTTPS: 443},
			Ports{Dashboard: 9001, HTTP: 9000, HTTPS: 443}, []PortState{"yours", "yours", "free"}, "this Levelrail", false},
		{"duplicate request", env(1, nil, nil), Ports{Dashboard: 9000, HTTP: 9000, HTTPS: 443},
			Ports{Dashboard: 9000, HTTP: 8081, HTTPS: 443}, []PortState{"free", "free", "free"}, "is free", false},
		{"nothing usable", PortEnv{Min: 1, Scan: 3, Probe: func(context.Context, int) PortState { return PortInUse }}, prefs.Want,
			Ports{}, []PortState{"in_use", "in_use", "in_use"}, "not visible", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanPorts(context.Background(), tc.env, prefs.Specs(tc.want))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			out := Ports{Dashboard: got[0].Recommended, HTTP: got[1].Recommended, HTTPS: got[2].Recommended}
			if out != tc.wantOut {
				t.Errorf("recommended = %+v, want %+v", out, tc.wantOut)
			}
			for i, s := range tc.states {
				if got[i].State != s {
					t.Errorf("%s state = %s, want %s", got[i].Role, got[i].State, s)
				}
			}
			if !strings.Contains(got[0].Reason, tc.reason) {
				t.Errorf("reason %q lacks %q", got[0].Reason, tc.reason)
			}
		})
	}
}

func TestPortPrefsEnvAndSavedPorts(t *testing.T) {
	look := func(k string) (string, bool) {
		v := map[string]string{EnvDashboardPort: "9100", EnvPortScan: "3"}[k]
		return v, v != ""
	}
	p, err := PortPrefsFromEnv(look)
	if err != nil || p.Want.Dashboard != 9100 || p.From.Dashboard != 9100 || p.Scan != 3 {
		t.Fatalf("prefs %+v err %v", p, err)
	}
	if _, err := PortPrefsFromEnv(func(string) (string, bool) { return "70000", true }); err == nil {
		t.Fatal("an out of range seed must be refused")
	}
	dir := t.TempDir()
	if _, ok, err := LoadPorts(dir); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	want := Ports{Dashboard: 9100, HTTP: 9101, HTTPS: 9102, Agent: 9103}
	if err := SavePorts(dir, want); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := LoadPorts(dir); !ok || err != nil || got != want {
		t.Fatalf("got %+v ok=%v err=%v", got, ok, err)
	}
	// A saved choice alone must not stop a reset before the first start.
	if err := Wipe(dir); err != nil {
		t.Fatal(err)
	}
}

func TestWipe(t *testing.T) {
	t.Run("removes contents of a local instance dir", func(t *testing.T) {
		dir := t.TempDir()
		if err := MarkInstance(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "x.db"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Wipe(dir); err != nil {
			t.Fatalf("Wipe() = %v", err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("dir still has %d entries", len(entries))
		}
	})
	t.Run("refuses a foreign non-empty dir", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "precious"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Wipe(dir); err == nil {
			t.Fatal("Wipe() = nil, want refusal")
		}
		if _, err := os.Stat(filepath.Join(dir, "precious")); err != nil {
			t.Errorf("file was removed: %v", err)
		}
	})
	t.Run("missing and empty dirs are fine", func(t *testing.T) {
		if err := Wipe(filepath.Join(t.TempDir(), "absent")); err != nil {
			t.Errorf("missing dir: %v", err)
		}
		if err := Wipe(t.TempDir()); err != nil {
			t.Errorf("empty dir: %v", err)
		}
	})
}

func TestLegacyAdminAndSetupLink(t *testing.T) {
	dir := t.TempDir()
	if _, ok, err := LoadAdmin(dir); ok || err != nil {
		t.Fatalf("fresh dir LoadAdmin = %v, %v", ok, err)
	}
	if got := SetupLink(dir, "http://localhost:8080"); got != "" {
		t.Fatalf("SetupLink without a token = %q", got)
	}
	if err := os.WriteFile(AdminFilePath(dir), []byte(`{"username":"admin","password":"pw"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if a, ok, err := LoadAdmin(dir); !ok || err != nil || a.Password != "pw" {
		t.Fatalf("LoadAdmin = %+v, %v, %v", a, ok, err)
	}
	if err := os.WriteFile(SetupTokenPath(dir), []byte("tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, want := SetupLink(dir, "http://localhost:8080"), "http://localhost:8080/login#setup=tok"; got != want {
		t.Fatalf("SetupLink = %q, want %q", got, want)
	}
}

func TestStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok, err := ReadState(dir); ok || err != nil {
		t.Fatalf("empty ReadState = %v, %v", ok, err)
	}
	if err := WriteState(State{PID: 42, DataDir: dir, HTTPPort: 8081}); err != nil {
		t.Fatal(err)
	}
	st, ok, err := ReadState(dir)
	if err != nil || !ok || st.PID != 42 || st.HTTPPort != 8081 {
		t.Fatalf("ReadState = %+v, %v, %v", st, ok, err)
	}
	ClearState(dir)
	if _, ok, _ := ReadState(dir); ok {
		t.Error("state survived ClearState")
	}
}

func TestResetMarker(t *testing.T) {
	dir := t.TempDir()
	if ResetRequested(dir) {
		t.Fatal("marker present before RequestReset")
	}
	if err := RequestReset(dir); err != nil {
		t.Fatal(err)
	}
	if !ResetRequested(dir) {
		t.Fatal("marker missing after RequestReset")
	}
}

func TestDetectDocker(t *testing.T) {
	home := "/home/dev"
	sockets := func(live ...string) DockerEnv {
		set := map[string]bool{}
		for _, s := range live {
			set[s] = true
		}
		return DockerEnv{
			Getenv: func(k string) string {
				if k == "HOME" {
					return home
				}
				return ""
			},
			Exists: func(p string) bool { return set[p] },
			Dial: func(p string) error {
				if set[p] {
					return nil
				}
				return errors.New("refused")
			},
			GOOS: "darwin",
		}
	}
	t.Run("docker desktop user socket wins over the system default", func(t *testing.T) {
		got, err := DetectDocker(sockets(filepath.Join(home, ".docker", "run", "docker.sock"), "/var/run/docker.sock"))
		if err != nil || got != filepath.Join(home, ".docker", "run", "docker.sock") {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("orbstack socket is found and ranks before the system default", func(t *testing.T) {
		sock := filepath.Join(home, ".orbstack", "run", "docker.sock")
		got, err := DetectDocker(sockets(sock, "/var/run/docker.sock"))
		if err != nil || got != sock {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("falls back to the system socket", func(t *testing.T) {
		got, err := DetectDocker(sockets("/var/run/docker.sock"))
		if err != nil || got != "/var/run/docker.sock" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("explicit DOCKER_HOST first", func(t *testing.T) {
		env := sockets("/custom.sock", "/var/run/docker.sock")
		env.Getenv = func(k string) string {
			if k == "DOCKER_HOST" {
				return "unix:///custom.sock"
			}
			return ""
		}
		if got, err := DetectDocker(env); err != nil || got != "/custom.sock" {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("stale socket file is an error with a fix", func(t *testing.T) {
		env := sockets()
		env.Exists = func(p string) bool { return p == "/var/run/docker.sock" }
		if _, err := DetectDocker(env); !errors.Is(err, ErrDockerUnreachable) {
			t.Fatalf("err = %v, want ErrDockerUnreachable", err)
		}
	})
	t.Run("nothing found", func(t *testing.T) {
		if _, err := DetectDocker(sockets()); !errors.Is(err, ErrDockerUnreachable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestDetectDockerWindowsPipes(t *testing.T) {
	pipes := func(live ...string) DockerEnv {
		set := map[string]bool{}
		for _, s := range live {
			set[s] = true
		}
		return DockerEnv{
			Getenv: func(string) string { return "" },
			Exists: func(string) bool { return true },
			Dial: func(p string) error {
				if set[p] {
					return nil
				}
				return errors.New("refused")
			},
			GOOS: "windows",
		}
	}
	t.Run("docker pipe is the default", func(t *testing.T) {
		got, err := DetectDocker(pipes(windowsDockerPipe, windowsPodmanPipe))
		if err != nil || got != windowsDockerPipe {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("podman machine pipe is found when docker is absent", func(t *testing.T) {
		got, err := DetectDocker(pipes(windowsPodmanPipe))
		if err != nil || got != windowsPodmanPipe {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("explicit DOCKER_HOST pipe comes first and keeps its scheme", func(t *testing.T) {
		custom := "npipe:////./pipe/custom"
		env := pipes(custom, windowsDockerPipe)
		env.Getenv = func(k string) string {
			if k == "DOCKER_HOST" {
				return custom
			}
			return ""
		}
		if got, err := DetectDocker(env); err != nil || got != custom {
			t.Fatalf("got %q, %v", got, err)
		}
	})
	t.Run("tcp endpoints are still not candidates", func(t *testing.T) {
		env := pipes()
		env.Getenv = func(k string) string {
			if k == "DOCKER_HOST" {
				return "tcp://10.0.0.1:2375"
			}
			return ""
		}
		for _, c := range DockerSocketCandidates(env) {
			if strings.HasPrefix(c, "tcp:") {
				t.Fatalf("tcp candidate %q", c)
			}
		}
	})
	t.Run("other systems never try pipes", func(t *testing.T) {
		env := pipes(windowsDockerPipe)
		env.GOOS = "linux"
		if _, err := DetectDocker(env); !errors.Is(err, ErrDockerUnreachable) {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestDockerFixMentionsPlatform(t *testing.T) {
	for goos, want := range map[string]string{"darwin": "Docker Desktop", "linux": "systemctl", "windows": "Podman"} {
		if got := DockerFix(goos, nil); !bytes.Contains([]byte(got), []byte(want)) {
			t.Errorf("DockerFix(%q) = %q, want mention of %q", goos, got, want)
		}
	}
}
