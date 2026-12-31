package docker

import "testing"

func TestNamedContextNeverFallsBack(t *testing.T) {
	for name, want := range map[string]string{
		"gone":    "unix:///unavailable-docker-context/gone",
		"default": "unix:///var/run/docker.sock",
	} {
		env := lookupFrom(map[string]string{"DOCKER_CONTEXT": name, "HOME": t.TempDir()})
		other := func(string) bool { return true }
		got := detectRuntimeSocketProbe(env, other, other, "darwin")
		if got.Host != want || ConnectHost(got, "darwin") != want {
			t.Errorf("%s: %+v", name, got)
		}
	}
}
