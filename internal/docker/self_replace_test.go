package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
)

const selfID = "0123456789ab0123456789ab0123456789ab0123456789ab0123456789ab0123"

func selfFixture(t *testing.T, patch string) *SelfContainer {
	t.Helper()
	s := &SelfContainer{hostName: "nas"}
	base := `{"Id":"` + selfID + `","Name":"/srv-levelrail-1","Image":"sha256:old",
	"HostConfig":{"NetworkMode":"srv_default","Binds":["/var/run/docker.sock:/var/run/docker.sock"],"GroupAdd":["0"],"CpuShares":512,
	  "PortBindings":{"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}]},"RestartPolicy":{"Name":"no"}},
	"Config":{"Hostname":"0123456789ab","Image":"ghcr.io/acme/rail:latest","User":"0:0",
	  "Env":["PATH=/usr/bin","APP_HTTP_ADDR=:8080","APP_ADMIN_PASSWORD=s3cret"],"Entrypoint":["/app/rail"],"WorkingDir":"/app",
	  "Labels":{"com.docker.compose.project":"srv","com.docker.compose.image":"sha256:old","org.opencontainers.image.version":"1.0.0"}},
	"Mounts":[{"Type":"bind","Source":"/var/run/docker.sock","Destination":"/var/run/docker.sock","RW":true},
	  {"Type":"volume","Name":"anon1","Source":"/v/anon1","Destination":"/var/lib/data","RW":true}],
	"NetworkSettings":{"Networks":{
	  "srv_default":{"Aliases":["levelrail","0123456789ab"],"IPAMConfig":{"IPv4Address":"10.1.0.9"},"IPAddress":"10.1.0.9","NetworkID":"n1"},
	  "proxy":{"Aliases":["rail"],"NetworkID":"n2"}}}}`
	for _, doc := range []string{base, patch} {
		if doc == "" {
			continue
		}
		if err := json.Unmarshal([]byte(doc), &s.inspect); err != nil {
			t.Fatal(err)
		}
	}
	s.defaults = container.Config{
		Env: []string{"PATH=/usr/bin", "APP_HTTP_ADDR=:8080"}, Entrypoint: []string{"/app/rail"}, WorkingDir: "/app", User: "nonroot",
		Labels: map[string]string{"org.opencontainers.image.version": "1.0.0"},
	}
	return s
}

func TestReplacementKeepsLiveSettingsAndDropsOldImageDefaults(t *testing.T) {
	s := selfFixture(t, "")
	cfg := s.replacementConfig("ghcr.io/acme/rail:1.1.0", "sha256:new")
	if !slices.Equal(cfg.Env, []string{"APP_ADMIN_PASSWORD=s3cret"}) {
		t.Errorf("env = %v", cfg.Env)
	}
	if cfg.Entrypoint != nil || cfg.WorkingDir != "" || cfg.Hostname != "" || cfg.User != "0:0" {
		t.Errorf("config = %+v", cfg)
	}
	if len(cfg.Labels) != 3 || cfg.Labels[OriginalImageLabel] != "ghcr.io/acme/rail:latest" || cfg.Labels["com.docker.compose.project"] != "srv" || cfg.Labels[composeImageLabel] != "sha256:new" {
		t.Errorf("labels = %v", cfg.Labels)
	}
	h := s.hostConfig()
	if !slices.Contains(h.Binds, "anon1:/var/lib/data") || len(h.Binds) != 2 || h.CPUShares != 512 || len(h.PortBindings) != 1 {
		t.Errorf("host config = %+v", h)
	}
	primary, extra := s.networks()
	ep := primary["srv_default"]
	if ep == nil || !slices.Equal(ep.Aliases, []string{"levelrail"}) || addrString(ep.IPAMConfig.IPv4Address) != "10.1.0.9" || ep.IPAddress.IsValid() {
		t.Errorf("primary = %+v", ep)
	}
	if len(primary) != 1 || len(extra) != 1 || extra["proxy"] == nil {
		t.Errorf("networks = %v / %v", primary, extra)
	}
	if s.inspect.Config.Labels[composeImageLabel] != "sha256:old" || len(s.inspect.HostConfig.Binds) != 1 {
		t.Error("the inspected container was modified, a second call would differ")
	}
}

func TestReplaceBlocker(t *testing.T) {
	for name, tt := range map[string]struct{ patch, dir, want string }{
		"supported":     {"", "/var/lib/data", ""},
		"below a mount": {"", "/var/lib/data/sub", ""},
		"not mounted":   {"", "/app/data", "not on a writable volume"},
		"removed on stop": {
			`{"HostConfig":{"AutoRemove":true}}`, "/var/lib/data", "--rm",
		},
		"swarm":          {`{"Config":{"Labels":{"com.docker.swarm.service.id":"x"}}}`, "/var/lib/data", "Swarm"},
		"kubernetes":     {`{"Config":{"Labels":{"io.kubernetes.pod.uid":"x"}}}`, "/var/lib/data", "Kubernetes"},
		"shared network": {`{"HostConfig":{"NetworkMode":"container:abc"}}`, "/var/lib/data", "network"},
	} {
		t.Run(name, func(t *testing.T) {
			got := selfFixture(t, tt.patch).ReplaceBlocker(tt.dir)
			if (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
				t.Fatalf("blocker = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAWorkingUpgradeHelperIsNeverRemoved(t *testing.T) {
	for name, tt := range map[string]struct {
		state       string
		wantRemoved bool
	}{
		"working": {`{"Running":true}`, false},
		"looping": {`{"Running":true,"Restarting":true}`, true},
		"stopped": {`{"Running":false}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			removed, created := false, false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodDelete:
					removed = true
					if r.URL.Query().Get("force") == "1" {
						t.Error("the helper was removed by force")
					}
					w.WriteHeader(http.StatusNoContent)
				case strings.HasSuffix(r.URL.Path, "/create"):
					created = true
					w.WriteHeader(http.StatusInternalServerError)
				case strings.HasSuffix(r.URL.Path, "/json"):
					_, _ = w.Write([]byte(`{"Id":"h1","Name":"/srv-upgrade-helper","State":` + tt.state + `,"HostConfig":{},"Config":{"Labels":{"` + UpgradeHelperLabel + `":"su-1"}}}`))
				default:
					_, _ = w.Write([]byte("{}"))
				}
			}))
			defer srv.Close()
			t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
			c, err := NewClient()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = c.Close() }()
			err = c.RemoveLostUpgradeHelper(context.Background(), "srv")
			if removed != tt.wantRemoved || errors.Is(err, ErrUpgradeHelperRunning) == tt.wantRemoved {
				t.Fatalf("sweep: removed = %v, err = %v", removed, err)
			}
			if name != "working" {
				return
			}
			err = c.StartUpgradeHelper(context.Background(), selfFixture(t, ""), "img", "su-2", nil, nil)
			if !errors.Is(err, ErrUpgradeHelperRunning) || removed || created {
				t.Fatalf("start: removed = %v created = %v err = %v", removed, created, err)
			}
		})
	}
}

func TestSelfManagerHostAndBlockerCode(t *testing.T) {
	s := selfFixture(t, `{"Mounts":[{"Type":"volume","Source":"/volume1/@docker/volumes/data/_data","Destination":"/data","RW":true}]}`)
	if s.Manager() != "compose" || s.Host() != "synology" {
		t.Fatalf("manager = %q host = %q", s.Manager(), s.Host())
	}
	if code, why := s.Blocker("/elsewhere"); code != "data_not_on_volume" || why == "" {
		t.Fatalf("code = %q why = %q", code, why)
	}
}

func TestReplacementKeepsAFixedMACAddress(t *testing.T) {
	const mac = "02:42:ac:11:00:09"
	for name, tt := range map[string]struct{ api, legacy, want string }{
		"current engine":        {"1.52", `{"Id":"` + selfID + `","Config":{"MacAddress":"` + mac + `"}}`, mac},
		"no fixed address":      {"1.52", `{"Id":"` + selfID + `","Config":{}}`, ""},
		"no per network option": {"1.43", `{"Id":"` + selfID + `","Config":{"MacAddress":"` + mac + `"}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			was := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(was) })
			t.Setenv("DOCKER_API_VERSION", tt.api)
			c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
				if !strings.HasPrefix(r.URL.Path, "/v"+min(tt.api, legacyAPI)+"/") {
					t.Errorf("read at %s", r.URL.Path)
				}
				_, _ = w.Write([]byte(tt.legacy))
			})
			s := selfFixture(t, "")
			s.mac = c.fixedMAC(context.Background(), selfID)
			primary, _ := s.networks()
			s.placeMAC(primary, c.cli.ClientVersion())
			if got := primary["srv_default"].MacAddress.String(); got != tt.want {
				t.Errorf("mac = %q, want %q", got, tt.want)
			}
			if lost := tt.want == "" && strings.Contains(tt.legacy, mac); lost != strings.Contains(logs.String(), "loses its fixed MAC") {
				t.Errorf("logs = %s", logs.String())
			}
		})
	}
}
