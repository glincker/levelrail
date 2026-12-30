package localmode

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestNamedEngineNeverFallsBack(t *testing.T) {
	for key, value := range map[string]string{
		"DOCKER_HOST":    "unix:///missing.sock",
		"DOCKER_CONTEXT": "gone",
	} {
		env := DockerEnv{
			Getenv: func(k string) string {
				switch k {
				case key:
					return value
				case "HOME":
					return "/home/dev"
				}
				return ""
			},
			Exists:   func(p string) bool { return p == "/var/run/docker.sock" },
			Dial:     func(string) error { return nil },
			GOOS:     "darwin",
			ReadFile: func(string) ([]byte, error) { return nil, os.ErrNotExist },
		}
		got, err := DetectDocker(env)
		if !errors.Is(err, ErrDockerUnreachable) || got != "" || !strings.Contains(err.Error(), key+"="+value) {
			t.Errorf("%s: got %q, %v", key, got, err)
		}
	}
}

func TestSavedAndDefaultContextNeverFallBack(t *testing.T) {
	for name, tc := range map[string]struct {
		env, config string
	}{
		"saved with docker context use": {config: `{"currentContext":"colima"}`},
		"DOCKER_CONTEXT=default":        {env: "default"},
	} {
		env := DockerEnv{
			Getenv: func(k string) string {
				switch k {
				case "DOCKER_CONTEXT":
					return tc.env
				case "HOME":
					return "/home/dev"
				}
				return ""
			},
			// Another engine answers, the chosen one and the default socket do not.
			Exists: func(p string) bool { return p == "/home/dev/.docker/run/docker.sock" },
			Dial:   func(string) error { return nil },
			GOOS:   "darwin",
			ReadFile: func(p string) ([]byte, error) {
				if tc.config != "" && strings.HasSuffix(p, "config.json") {
					return []byte(tc.config), nil
				}
				return nil, os.ErrNotExist
			},
		}
		if got, err := DetectDocker(env); !errors.Is(err, ErrDockerUnreachable) || got != "" {
			t.Errorf("%s: got %q, %v", name, got, err)
		}
	}
}
