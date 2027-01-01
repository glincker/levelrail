package runtimesettings

import (
	"errors"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
)

// CI runner settings: one single use GitHub Actions runner container per queued job.
const (
	KeyCIRunnersEnabled      = "ci_runners.enabled"
	KeyCIRunnersNode         = "ci_runners.node"
	KeyCIRunnersRepositories = "ci_runners.repositories"
	KeyCIRunnersLabel        = "ci_runners.label"
	KeyCIRunnersImage        = "ci_runners.image"
	KeyCIRunnersMax          = "ci_runners.max"
	KeyCIRunnersCPUs         = "ci_runners.cpus"
	KeyCIRunnersMemoryMB     = "ci_runners.memory_mb"
	KeyCIRunnersPIDs         = "ci_runners.pids"
	KeyCIRunnersTimeout      = "ci_runners.timeout"
)

// CIRunnerLocalNodePrefix starts the id of the control plane's own node.
const CIRunnerLocalNodePrefix = "local_"

var (
	ciRunnerName  = lazyre.New(`^[A-Za-z0-9._-]{0,64}$`)
	ciRunnerRepo  = lazyre.New(`^[A-Za-z0-9-]{1,39}/[A-Za-z0-9._-]{1,100}$`)
	ciRunnerImage = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._/:@-]{0,254}$`)
)

func ciRunnerNodeCheck(v string) error {
	// ref: a4e5b675900a
	if !ciRunnerName.MatchString(v) {
		return errors.New("enter a node id")
	}
	if v == "local" || strings.HasPrefix(v, CIRunnerLocalNodePrefix) {
		return errors.New("the control plane node cannot run CI runners")
	}
	return nil
}

func ciRunnerLabelCheck(v string) error {
	switch strings.ToLower(v) {
	case "", "self-hosted", "linux", "x64", "arm64":
		return errors.New("choose a label of your own, not one GitHub assigns")
	}
	if !ciRunnerName.MatchString(v) {
		return errors.New("use only letters, digits, dot, dash and underscore")
	}
	return nil
}

func ciRunnerImageCheck(v string) error {
	if !ciRunnerImage.MatchString(v) {
		return errors.New("enter a container image reference")
	}
	return nil
}

func ciRunnerRepoCheck(v string) error {
	if !ciRunnerRepo.MatchString(v) {
		return errors.New("enter each repository as owner/name")
	}
	return nil
}

func init() {
	cat := CategoryExperimental
	Register(Definition{
		Key: KeyCIRunnersEnabled, Category: cat, Kind: KindBool, Default: "false", Env: "APP_CI_RUNNERS_ENABLED", Apply: ApplyLive,
		TrueIsWeaker: true, FailClosed: true,
		Title:       "CI runners: enabled",
		Description: "Starts a single use GitHub Actions runner container for each queued job that asks for the runner label. Private repositories on the list only. The GitHub App needs repository Administration write and Actions read. Runners are blocked from private networks and the node's recorded addresses. Keep fork pull request workflows off in the listed repositories. Docker builds, service containers and container jobs do not work on these runners.",
	})
	Register(Definition{
		Key: KeyCIRunnersNode, Category: cat, Kind: KindString, Default: "", Env: "APP_CI_RUNNERS_NODE", Apply: ApplyLive,
		CheckValue: ciRunnerNodeCheck, ReplaceIsWeaker: true, FailClosed: true,
		Title:       "CI runners: build node",
		Description: "Id of the build node runner containers start on. It must take builds and no apps, and must not be a personal builder. The control plane and cluster agents are refused. Empty means no runner starts.",
	})
	Register(Definition{
		Key: KeyCIRunnersRepositories, Category: cat, Kind: KindStringList, Default: "", Env: "APP_CI_RUNNERS_REPOSITORIES", Apply: ApplyLive,
		CheckItem: ciRunnerRepoCheck, AdditionIsWeaker: true, FailClosed: true,
		Title:       "CI runners: repositories",
		Description: "Private repositories, as owner/name, whose jobs may run here. Empty means none. Anyone who can change a workflow in these repositories can run code on the build node.",
	})
	Register(Definition{
		Key: KeyCIRunnersLabel, Category: cat, Kind: KindString, Default: "ci-runner", Env: "APP_CI_RUNNERS_LABEL", Apply: ApplyLive,
		CheckValue: ciRunnerLabelCheck, FailClosed: true,
		Title:       "CI runners: label",
		Description: "A job runs here only when its runs-on list contains this label.",
	})
	Register(Definition{
		Key: KeyCIRunnersImage, Category: cat, Kind: KindString, Default: "ghcr.io/actions/actions-runner:2.339.1", Env: "APP_CI_RUNNERS_IMAGE", Apply: ApplyLive,
		CheckValue: ciRunnerImageCheck, ReplaceIsWeaker: true, GuardReset: true, FailClosed: true,
		Title:       "CI runners: image",
		Description: "Runner image. It must hold the GitHub runner at /home/runner. GitHub refuses runners that fall too far behind, so update the version from time to time.",
	})
	registerLimit(Definition{
		Key: KeyCIRunnersMax, Category: cat, Default: "1", Env: "APP_CI_RUNNERS_MAX", Apply: ApplyLive, HigherIsWeaker: true,
		Title:       "CI runners: most at once",
		Description: "Runners that may run at the same time, from 1 to 10. Further jobs wait.",
	}, 1, 10)
	registerLimit(Definition{
		Key: KeyCIRunnersCPUs, Category: cat, Default: "2", Env: "APP_CI_RUNNERS_CPUS", Apply: ApplyLive, HigherIsWeaker: true,
		Title:       "CI runners: CPUs",
		Description: "CPUs for each runner, from 1 to 64.",
	}, 1, 64)
	registerLimit(Definition{
		Key: KeyCIRunnersMemoryMB, Category: cat, Default: "4096", Env: "APP_CI_RUNNERS_MEMORY_MB", Apply: ApplyLive, HigherIsWeaker: true,
		Title:       "CI runners: memory",
		Description: "Megabytes of memory for each runner, without extra swap, from 512 to 131072.",
	}, 512, 131072)
	registerLimit(Definition{
		Key: KeyCIRunnersPIDs, Category: cat, Default: "1024", Env: "APP_CI_RUNNERS_PIDS", Apply: ApplyLive, HigherIsWeaker: true,
		Title:       "CI runners: processes",
		Description: "Most processes in each runner, from 64 to 32768.",
	}, 64, 32768)
	Register(Definition{
		Key: KeyCIRunnersTimeout, Category: cat, Kind: KindDuration, Default: "30m", Env: "APP_CI_RUNNERS_TIMEOUT", Apply: ApplyLive,
		CheckValue: durationRangeCheck(time.Minute, 6*time.Hour), HigherIsWeaker: true,
		Title:       "CI runners: time limit",
		Description: "A runner is killed after this long, whether or not its job finished, from 1m to 6h.",
	})
}
