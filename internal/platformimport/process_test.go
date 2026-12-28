package platformimport

import (
	"context"
	"strings"
	"testing"
)

type fakeProbe map[string]string

func (f fakeProbe) RunProbe(_ context.Context, probe, unit string) ([]byte, error) {
	return []byte(f[probe+unit]), nil
}

func TestDiscoverProcesses(t *testing.T) {
	probe := fakeProbe{ //nolint:gosec // made-up credentials the import must hide
		"pm2":   `[{"name":"api","pid":10,"pm2_env":{"pm_exec_path":"/srv/api/server.js","exec_interpreter":"node","pm_cwd":"/srv/api","env":{"PATH":"/bin","DATABASE_URL":"postgres://u:hunter2@db/x","PORT":"3000"}}}]`,
		"units": "worker.service loaded active running w\nssh.service loaded active running s\n",
		"unitworker.service": "Id=worker.service\nMainPID=20\nWorkingDirectory=/opt/worker\nEnvironment=API_TOKEN=abc123\n" +
			"ExecStart={ path=/usr/bin/python3 ; argv[]=/usr/bin/python3 /opt/worker/run.py --token abc123 ; ignore_errors=no }\n",
		"unitssh.service": "Id=ssh.service\nExecStart={ path=/usr/sbin/sshd ; argv[]=/usr/sbin/sshd -D ; ignore_errors=no }\n",
		"ports":           `LISTEN 0 128 0.0.0.0:8000 0.0.0.0:* users:(("python3",pid=20,fd=3))`,
	}
	plan, err := DiscoverProcesses(context.Background(), probe)
	if err != nil || len(plan.Processes) != 2 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	api, worker := plan.Processes[0], plan.Processes[1]
	if api.Runtime != RuntimeNode || api.Port != 3000 || strings.Join(api.EnvNames, ",") != "DATABASE_URL,PORT" {
		t.Errorf("api = %+v", api)
	}
	if worker.Runtime != RuntimePython || worker.Port != 8000 || strings.Contains(worker.Command, "abc123") {
		t.Errorf("worker = %+v", worker)
	}
}
