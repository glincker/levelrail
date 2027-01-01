// Package ghrunner holds the pure parts of single use GitHub Actions runners:
// the workflow_job payload, label matching, container limits and the job pool.
package ghrunner

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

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
