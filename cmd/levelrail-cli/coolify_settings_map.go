package main

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/platformimport"
	"github.com/glincker/levelrail/internal/spec"
)

const (
	railpackNodeKey = "RAILPACK_NODE_VERSION"
	runOptionsField = "custom_docker_run_options"
)

var (
	nodeVersionRe = regexp.MustCompile(`^v?\d+(\.(\d+|x)){0,2}$`)
	capNameRe     = regexp.MustCompile(`^[A-Z_]{1,32}$`)
	flagNameRe    = regexp.MustCompile(`^--?[a-z][a-z-]{0,31}$`)
)

// mapNodePin turns a Nixpacks or Node version variable into the one Railpack reads.
func mapNodePin(envs []coolifyEnvVar, svc *mappedService, issues []migrationIssue) []migrationIssue {
	// ref: fb3b98983e1a
	if slices.Contains(svc.EnvKeys, railpackNodeKey) {
		return issues
	}
	for _, e := range envs {
		if !slices.Contains(platformimport.NodePinKeys, e.Key) {
			continue
		}
		v := strings.TrimSpace(e.RealValue)
		if v == "" {
			v = strings.TrimSpace(e.Value)
		}
		if svc.BuildType != spec.BuildRailpack || !nodeVersionRe.MatchString(v) {
			return appendIssue(issues, "node_version", issuePlanned, fmt.Sprintf("the source pins Node through %s: pin it in the repository with engines.node in package.json or a .node-version file, which Railpack reads", e.Key))
		}
		svc.EnvKeys = append(svc.EnvKeys, railpackNodeKey)
		sort.Strings(svc.EnvKeys)
		svc.BuildTimeKeys = append(svc.BuildTimeKeys, railpackNodeKey)
		if svc.EnvLiteral == nil {
			svc.EnvLiteral = map[string]string{}
		}
		svc.EnvLiteral[railpackNodeKey] = v
		return appendIssue(issues, "node_version", issueReview, fmt.Sprintf("the Node pin in %s is carried as %s=%s", e.Key, railpackNodeKey, v))
	}
	return issues
}

// mapRunOptions maps the docker run flags app.yaml can express; others are reported by flag name only, since values can hold secrets.
func mapRunOptions(raw string, svc *mappedService, issues []migrationIssue) []migrationIssue {
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return issues
	}
	if svc.BuildType == spec.BuildStatic {
		return appendIssue(issues, runOptionsField, issueDropped, "custom docker run options are not copied: a static site has no running container")
	}
	rt := spec.RuntimeOptions{}
	var copied, dropped, caps []string
	for i := 0; i < len(fields); i++ {
		flag, val, hasVal := strings.Cut(fields[i], "=")
		if !strings.HasPrefix(flag, "-") {
			continue
		}
		if !hasVal && i+1 < len(fields) && !strings.HasPrefix(fields[i+1], "-") {
			i++
			val = fields[i]
		}
		val = strings.Trim(val, `"'`)
		if flag == "--cap-add" {
			if c := spec.NormalizeCap(val); capNameRe.MatchString(c) {
				caps = append(caps, c)
				continue
			}
		}
		next := rt
		next.Ulimits, next.Sysctls = maps.Clone(rt.Ulimits), maps.Clone(rt.Sysctls)
		if setRunOption(&next, flag, val) && next.Validate() == nil {
			rt = next
			copied = append(copied, flag)
		} else if flagNameRe.MatchString(flag) {
			dropped = append(dropped, flag)
		}
	}
	if len(copied) > 0 {
		svc.Runtime = &rt
		issues = appendIssue(issues, runOptionsField, issueReview, "copied to runtime options: "+strings.Join(copied, ", "))
	}
	if rt.ShmSize != "" {
		issues = appendIssue(issues, runOptionsField, issuePlanned, "shm_size "+rt.ShmSize+" is in app.yaml but --apply cannot set it through the API, set it by hand")
	}
	if len(caps) > 0 {
		issues = appendIssue(issues, runOptionsField, issuePlanned, fmt.Sprintf("added capabilities %s are not copied: enable runtime.cap_add_enabled, then add them under runtime.cap_add", strings.Join(caps, ", ")))
	}
	if len(dropped) > 0 {
		issues = appendIssue(issues, runOptionsField, issueDropped, "not copied, translate by hand: "+strings.Join(dropped, ", "))
	}
	return issues
}

func setRunOption(rt *spec.RuntimeOptions, flag, val string) bool {
	if val == "" {
		return false
	}
	switch flag {
	case "--ulimit":
		name, limits, ok := strings.Cut(val, "=")
		softText, hardText, hasHard := strings.Cut(limits, ":")
		if !hasHard {
			hardText = softText
		}
		soft, errSoft := strconv.ParseInt(softText, 10, 64)
		hard, errHard := strconv.ParseInt(hardText, 10, 64)
		if !ok || errSoft != nil || errHard != nil {
			return false
		}
		if rt.Ulimits == nil {
			rt.Ulimits = map[string]spec.Ulimit{}
		}
		rt.Ulimits[name] = spec.Ulimit{Soft: soft, Hard: hard}
	case "--sysctl":
		k, v, ok := strings.Cut(val, "=")
		if !ok {
			return false
		}
		if rt.Sysctls == nil {
			rt.Sysctls = map[string]string{}
		}
		rt.Sysctls[k] = v
	case "--add-host":
		rt.ExtraHosts = append(slices.Clip(rt.ExtraHosts), strings.Replace(val, "=", ":", 1))
	case "--dns":
		rt.DNS = append(slices.Clip(rt.DNS), val)
	case "--pids-limit":
		n, err := strconv.Atoi(val)
		if err != nil || n <= 0 {
			return false
		}
		rt.PidsLimit = n
	case "--shm-size":
		rt.ShmSize = strings.TrimSuffix(strings.ToLower(val), "b")
	default:
		return false
	}
	return true
}

// applyRuntime sets the options the runtime API can edit; shm_size is reported at mapping time.
func applyRuntime(ctx context.Context, client *Client, name string, a *mappedApp) string {
	rt := a.Service.Runtime
	if rt == nil || (len(rt.Ulimits) == 0 && len(rt.Sysctls) == 0 && len(rt.ExtraHosts) == 0 && len(rt.DNS) == 0 && rt.PidsLimit == 0) {
		return stateSkipped
	}
	cur, err := client.GetServiceRuntime(ctx, name, name)
	if err == nil {
		next := cur.Runtime
		for k, u := range rt.Ulimits {
			if next.Ulimits == nil {
				next.Ulimits = map[string]apiclient.RuntimeUlimit{}
			}
			next.Ulimits[k] = apiclient.RuntimeUlimit{Soft: u.Soft, Hard: u.Hard}
		}
		if len(rt.Sysctls) > 0 {
			next.Sysctls = rt.Sysctls
		}
		next.ExtraHosts, next.DNS = rt.ExtraHosts, rt.DNS
		next.PidsLimit = rt.PidsLimit
		_, err = client.SetServiceRuntime(ctx, name, name, cur.Revision, next)
	}
	if err != nil {
		a.Issues = appendIssue(a.Issues, runOptionsField, issueReview, "runtime options were not applied, set them by hand: "+err.Error())
		return stateFailed
	}
	return stateDone
}

func applyTags(ctx context.Context, client *Client, name string, a *mappedApp) string {
	if len(a.Tags) == 0 {
		return stateSkipped
	}
	state := stateDone
	for _, tag := range a.Tags {
		if _, err := client.AttachAppTag(ctx, name, tag); err != nil {
			a.Issues = appendIssue(a.Issues, "tags", issueReview, fmt.Sprintf("tag %q was not attached: %v", tag, err))
			state = stateFailed
		}
	}
	return state
}
