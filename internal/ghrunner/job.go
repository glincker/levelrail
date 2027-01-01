// Package ghrunner holds the pure parts of single use GitHub Actions runners:
// the workflow_job payload, label matching, the container and the job pool.
package ghrunner

import (
	"encoding/json"
	"errors"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/registrypin"
	"sync"
)

// Event is the GitHub event name that carries jobs.
const Event = "workflow_job"

// JITEnv is how the runner reads its single use config without it being an argument.
const JITEnv = "ACTIONS_RUNNER_INPUT_JITCONFIG"

const namePrefix = "ci-job-"

// Job is a workflow_job delivery.
type Job struct {
	Action         string
	ID             int64
	Labels         []string
	RunnerName     string
	Repo           string
	Private        bool
	InstallationID int64
	RunID          int64
}

// ParseJob decodes a workflow_job payload.
func ParseJob(body []byte) (Job, error) {
	// ref: 560f0fe2903b
	var p struct {
		Action string `json:"action"`
		Job    struct {
			ID         int64    `json:"id"`
			Labels     []string `json:"labels"`
			RunnerName string   `json:"runner_name"`
			RunID      int64    `json:"run_id"`
		} `json:"workflow_job"`
		Repository struct {
			FullName string `json:"full_name"`
			Private  bool   `json:"private"`
		} `json:"repository"`
		Installation struct {
			ID int64 `json:"id"`
		} `json:"installation"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return Job{}, err
	}
	if p.Job.ID <= 0 || p.Installation.ID <= 0 || p.Repository.FullName == "" {
		return Job{}, errors.New("ghrunner: workflow_job payload missing required fields")
	}
	return Job{
		Action: p.Action, ID: p.Job.ID, Labels: p.Job.Labels, RunnerName: p.Job.RunnerName,
		Repo: p.Repository.FullName, Private: p.Repository.Private, InstallationID: p.Installation.ID, RunID: p.Job.RunID,
	}, nil
}

// Wants reports whether the job asks for label.
func Wants(labels []string, label string) bool {
	return slices.ContainsFunc(labels, func(l string) bool { return strings.EqualFold(l, label) })
}

// Satisfiable reports whether a linux runner of the node's Go arch carrying label meets every job label.
func Satisfiable(labels []string, label, arch string) bool {
	allowed := []string{"self-hosted", "linux", label}
	switch arch {
	case "amd64":
		allowed = append(allowed, "x64")
	case "arm64":
		allowed = append(allowed, "arm64")
	}
	for _, l := range labels {
		if !Wants(allowed, l) {
			return false
		}
	}
	return Wants(labels, label)
}

// RunnerName names the runner launched for a job; suffix keeps relaunches apart.
func RunnerName(jobID int64, suffix string) string {
	return namePrefix + strconv.FormatInt(jobID, 10) + "-" + suffix
}

// LaunchedFor returns the job id a runner name was launched for.
func LaunchedFor(runnerName string) (int64, bool) {
	rest, ok := strings.CutPrefix(runnerName, namePrefix)
	if !ok {
		return 0, false
	}
	id, _, ok := strings.Cut(rest, "-")
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	return n, err == nil && n > 0
}

var leftoverName = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^` + namePrefix + `[0-9]+-[0-9a-f]{8}(` + holderSuffix + `)?$`)
})

const holderSuffix = "-net"

// HolderName names the egress holder of a runner.
func HolderName(runnerName string) string { return runnerName + holderSuffix }

// Leftover reads a container name this package gives: the job, the runner it belongs to and
// whether it is the runner itself. Any other name is not ours to touch.
func Leftover(name string) (jobID int64, runnerName string, isRunner, ok bool) {
	if !leftoverName().MatchString(name) {
		return 0, "", false, false
	}
	jobID, ok = LaunchedFor(name)
	runnerName, holder := strings.CutSuffix(name, holderSuffix)
	return jobID, runnerName, !holder, ok
}

// Limits bounds one runner container.
type Limits struct {
	Image    string
	CPUs     int
	MemoryMB int
	PIDs     int
	Timeout  time.Duration
}

// EgressReadyMarker exists in the holder once its block rules are installed.
const EgressReadyMarker = "/tmp/ci-egress-ready"

// egressScript drops the node, private networks and cloud metadata, keeping the internet.
// IPv6 is dropped whole. Any failure exits before the marker is written.
const egressScript = `set -e
NS=$( { awk '$1=="nameserver"{print $2}' /etc/resolv.conf; sed -n 's/^# ExtServers: \[\(.*\)\]$/\1/p' /etc/resolv.conf | tr ' ' '\n' | grep -v '^host(' || true; } )
iptables -F OUTPUT
iptables -P OUTPUT DROP
iptables -A OUTPUT -o lo -j ACCEPT
iptables -A OUTPUT -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
for ns in $NS; do
  case "$ns" in *:*) continue ;; esac
  iptables -A OUTPUT -d "$ns" -p udp --dport 53 -j ACCEPT
  iptables -A OUTPUT -d "$ns" -p tcp --dport 53 -j ACCEPT
done
for d in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 168.63.129.16/32 172.16.0.0/12 192.0.0.0/24 192.168.0.0/16 198.18.0.0/15 224.0.0.0/3 $CI_BLOCK; do
  iptables -A OUTPUT -d "$d" -j REJECT
done
iptables -A OUTPUT -j ACCEPT
if ip6tables -L OUTPUT >/dev/null 2>&1; then
  ip6tables -F OUTPUT
  ip6tables -P OUTPUT DROP
  ip6tables -A OUTPUT -o lo -j ACCEPT
elif awk '$6!="lo" && $4=="00" {f=1} END{exit !f}' /proc/net/if_inet6 2>/dev/null || ip -6 route show default 2>/dev/null | grep -q .; then
  exit 1
fi
touch ` + EgressReadyMarker + `
sleep "$CI_HOLD_SECONDS"
`

// EgressHolder owns the runner's network namespace and installs the egress block in it.
// block lists extra node addresses; entries with a port are stripped, IPv6 is already dropped.
func EgressHolder(name, network string, block []string, hold time.Duration) docker.ContainerSpec {
	var v4 []string
	for _, a := range block {
		if host, _, err := net.SplitHostPort(a); err == nil {
			a = host
		}
		if a != "" && !strings.Contains(a, ":") {
			v4 = append(v4, a)
		}
	}
	return docker.ContainerSpec{
		Name:       name,
		Image:      registrypin.Netshoot,
		Entrypoint: []string{"sh", "-c"},
		Command:    []string{egressScript},
		CapAdd:     []string{"NET_ADMIN", "NET_RAW"},
		Env:        map[string]string{"CI_BLOCK": strings.Join(v4, " "), "CI_HOLD_SECONDS": strconv.Itoa(int(hold.Seconds()))},
		Network:    &docker.NetworkAttachment{Name: network},
	}
}

// Spec is the runner container: no mounts, no socket, no added privileges. The
// timeout wrapper bounds it on the node even if the control plane restarts.
func Spec(name, holderID, jitConfig string, l Limits) docker.ContainerSpec {
	memory := int64(l.MemoryMB) << 20
	return docker.ContainerSpec{
		Name:    name,
		Image:   l.Image,
		User:    "1001:1001",
		Env:     map[string]string{JITEnv: jitConfig},
		Command: []string{"/usr/bin/timeout", "--signal=KILL", strconv.Itoa(int(l.Timeout.Seconds())), "/home/runner/run.sh"},
		Resources: &docker.Resources{
			MemoryBytes: memory, SwapMemoryBytes: memory, NanoCPUs: int64(l.CPUs) * 1_000_000_000,
		},
		PidsLimit:   int64(l.PIDs),
		CapDrop:     []string{"ALL"},
		SecurityOpt: []string{"no-new-privileges:true"},
		NetworkMode: "container:" + holderID,
	}
}
