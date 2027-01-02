package deploy

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/frameworks"
	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/spec"
)

const stepBuildEnv = "build env"

// buildArgGitCommit matches the LEVELRAIL_GIT_COMMIT a running container gets.
const buildArgGitCommit = "LEVELRAIL_GIT_COMMIT"

var gitCommitSHA = lazyre.New(`^[0-9a-f]{7,64}$`)

// systemEnvGate holds the live deploy.system_env reader, wired at boot.
var systemEnvGate atomic.Pointer[func(context.Context) bool]

// SetSystemEnvEnabled wires the saved deploy.system_env setting; nil restores the env seed.
func SetSystemEnvEnabled(on func(context.Context) bool) {
	if on == nil {
		systemEnvGate.Store(nil)
		return
	}
	systemEnvGate.Store(&on)
}

func systemEnvEnabled(ctx context.Context) bool {
	if on := systemEnvGate.Load(); on != nil {
		return (*on)(ctx)
	}
	on, err := strconv.ParseBool(strings.TrimSpace(os.Getenv("APP_DEPLOY_SYSTEM_ENV")))
	return err != nil || on
}

// withCommitBuildArg returns args plus the deploy's commit. An explicit value wins.
func withCommitBuildArg(ctx context.Context, args map[string]string, sha string) map[string]string {
	if _, set := args[buildArgGitCommit]; set || !gitCommitSHA.MatchString(sha) || !systemEnvEnabled(ctx) {
		return args
	}
	out := make(map[string]string, len(args)+1)
	maps.Copy(out, args)
	out[buildArgGitCommit] = sha
	return out
}

// dockerfilePathOrDefault is the Dockerfile the build will read.
func dockerfilePathOrDefault(buildRoot, dockerfilePath string) string {
	if dockerfilePath != "" {
		return dockerfilePath
	}
	return filepath.Join(buildRoot, "Dockerfile")
}

// dockerfileArgNames lists the names a Dockerfile declares with ARG. An
// unreadable file yields none, so nothing extra is passed.
func dockerfileArgNames(path string) map[string]bool {
	raw, err := frameworks.ReadRepoFile(path)
	if err != nil {
		return nil
	}
	names := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.EqualFold(fields[0], "ARG") {
			continue
		}
		for _, f := range fields[1:] {
			names[strings.SplitN(f, "=", 2)[0]] = true
		}
	}
	return names
}

// dockerfileBuildArgs adds public literal env to a Dockerfile build, only for
// names the Dockerfile declares with ARG. Explicit build.args win.
func dockerfileBuildArgs(env map[string]spec.EnvVar, args map[string]string, dockerfile string, prefixes []string) map[string]string {
	declared := dockerfileArgNames(dockerfile)
	out := map[string]string{}
	for k, v := range staticBuildArgs(env, nil, prefixes) {
		if declared[k] {
			out[k] = v
		}
	}
	for k, v := range args {
		out[k] = v
	}
	if len(out) == 0 {
		return args
	}
	return out
}

// emitBuildEnvKeys logs which env names reach the build, never the values,
// so a missing NEXT_PUBLIC_ variable can be diagnosed from the build log.
func emitBuildEnvKeys(progress func(build.ProgressEvent), kind string, env map[string]string, appEnv int) {
	// An app with no env at all has nothing to explain.
	if progress == nil || (len(env) == 0 && appEnv == 0) {
		return
	}
	line := "build env (" + kind + "): none passed to the build; public-prefix literal app env vars are passed, secrets never are"
	if len(env) > 0 {
		keys := make([]string, 0, len(env))
		for k := range env {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		line = "build env (" + kind + "): passing " + strings.Join(keys, ", ")
	}
	progress(build.ProgressEvent{Step: stepBuildEnv, Log: line, Stream: "stdout"})
}
