package diagnose

import (
	"fmt"
	"regexp"
	"strings"
)

// GitSourceBuildPathField is the Change field a Dockerfile path fix edits.
const GitSourceBuildPathField = "git_source.build_path"

const maxDockerfileFixes = 3

var dockerfileMissingRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)failed to read dockerfile`),
	regexp.MustCompile(`(?i)cannot locate specified dockerfile`),
	regexp.MustCompile(`(?i)(?:open|read) [^\n]*dockerfile[^\n]*no such file or directory`),
	regexp.MustCompile(`(?i)dockerfile[^\n]*(?:not found|does not exist)`),
}

func ruleWrongDockerfilePath(in Input, lines []line) *Cause {
	f := in.Facts
	if !f.BuildFailed || f.BuildType != "dockerfile" {
		return nil
	}
	l, _, ok := firstMatchAny(lines, dockerfileMissingRes)
	if !ok {
		return nil
	}
	cause := &Cause{
		Code:        CauseWrongDockerfilePath,
		Title:       "The build cannot find the Dockerfile",
		Explanation: fmt.Sprintf("The build looked for %q in the repository and it is not there, so nothing was built.", displayPath(f.BuildPath)),
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
	}
	for _, c := range f.DockerfileCandidates {
		if c == f.BuildPath || len(cause.Fixes) == maxDockerfileFixes {
			continue
		}
		cause.Fixes = append(cause.Fixes, Fix{
			Label:    fmt.Sprintf("Build from %s instead", c),
			Kind:     FixPatch,
			Changes:  []Change{{Field: GitSourceBuildPathField, From: f.BuildPath, To: c}},
			Redeploy: true,
		})
	}
	if len(cause.Fixes) == 0 {
		cause.Fixes = []Fix{{
			Label: "Set the Dockerfile path in the app's build settings",
			Kind:  FixManual,
			Hint:  "No other Dockerfile was found in the repository. Commit one, or switch the build method to Railpack.",
		}}
	}
	return cause
}

func displayPath(p string) string {
	if p == "" {
		return "Dockerfile"
	}
	return p
}

// CauseBuildStepFailed is a failing Dockerfile RUN step with no known cause.
const CauseBuildStepFailed = "BUILD_STEP_FAILED"

var buildStepRe = regexp.MustCompile(`process "/bin/sh -c (.+)" did not complete successfully: exit code: (\d+)`)

// ruleBuildStepFailed names the failing RUN step and quotes its own error line,
// so a plain failing command is not blamed on dependency installation.
func ruleBuildStepFailed(_ Input, lines []line) *Cause {
	idx := -1
	var m []string
	for i, l := range lines {
		if mm := buildStepRe.FindStringSubmatch(l.text); mm != nil {
			// The build log carries the step's own error line; the attempt error does not.
			if idx < 0 || (l.source == "logs" && lines[idx].source != "logs") {
				idx, m = i, mm
			}
		}
	}
	if idx < 0 {
		return nil
	}
	ev := []Signal{evidence(lines[idx])}
	for i := idx - 1; i >= 0; i-- {
		if t := strings.TrimSpace(lines[i].text); t != "" && !strings.HasPrefix(t, "#") {
			ev = append([]Signal{evidence(lines[i])}, ev...)
			break
		}
	}
	return &Cause{
		Code:        CauseBuildStepFailed,
		Title:       "A build step failed",
		Explanation: fmt.Sprintf("The Dockerfile step %q exited with code %s, so the image was not built.", m[1], m[2]),
		Confidence:  ConfidenceHigh,
		Evidence:    ev,
		Fixes:       []Fix{{Label: "Run that command locally and fix its error", Kind: FixManual, Hint: "The quoted error line is the output of the failing step; fix the command or the files it reads."}},
	}
}
