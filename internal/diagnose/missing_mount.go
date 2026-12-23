package diagnose

import (
	"regexp"
	"strings"
)

// CauseMissingMount is a file or folder the app expects but no volume of it provides.
const CauseMissingMount = "MISSING_MOUNT"

var missingPathRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)ENOENT: no such file or directory, \w+ '(/[^']+)'`),
	regexp.MustCompile(`(?i)(?:open|stat|lstat|read|mkdir|chdir) (/[^\s:'"]+): (?:no such file or directory|permission denied)`),
	regexp.MustCompile(`(?i)(?:FileNotFoundError|PermissionError): \[Errno (?:2|13)\][^:]*: '(/[^']+)'`),
	regexp.MustCompile(`(?i)EACCES: permission denied, \w+ '(/[^']+)'`),
	regexp.MustCompile(`(?i)(/[^\s:'"]+)['"]?: (?:no such file or directory|permission denied)`),
}

// Image-owned folders: a miss there is an image problem, not a lost mount.
var imagePathPrefixes = []string{"/bin/", "/sbin/", "/usr/", "/lib/", "/lib64/", "/proc/", "/sys/", "/dev/"}

func pathUnder(path, dir string) bool {
	dir = strings.TrimRight(dir, "/")
	return path == dir || strings.HasPrefix(path, dir+"/")
}

func unmountedPath(lines []line, mounted []string) (line, string, bool) {
	for _, l := range lines {
		// "exec /x: no such file" is a start command problem, reported as such.
		if strings.Contains(l.text, "exec /") || strings.Contains(l.text, "exec: ") {
			continue
		}
		for _, re := range missingPathRes {
			m := re.FindStringSubmatch(l.text)
			if m == nil {
				continue
			}
			covered := false
			for _, dir := range append(append([]string{}, imagePathPrefixes...), mounted...) {
				covered = covered || pathUnder(m[1], dir)
			}
			if !covered {
				return l, m[1], true
			}
			break
		}
	}
	return line{}, "", false
}

// ApplyMissingMount makes a missing or unreadable path with no volume the primary
// cause, replacing any health check verdict. mounted holds the app's mount targets.
func ApplyMissingMount(res Result, in Input, mounted []string) (Result, bool) {
	if in.Facts.BuildFailed {
		return res, false
	}
	l, path, ok := unmountedPath(in.lines(), mounted)
	if !ok {
		return res, false
	}
	c := Cause{
		Code:        CauseMissingMount,
		Title:       "Missing mount or file",
		Explanation: "The app cannot use " + path + " and no volume or folder is mounted there. This is a missing mount or file, not a health check problem.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
		Fixes: []Fix{{
			N:     1,
			Label: "Add the volume or folder that provides " + path,
			Kind:  FixManual,
			Hint:  "If this app was copied from an existing container, that container's mounts were not carried over. Add them, or delete the copy and manage the original where it is.",
		}},
	}
	causes := []Cause{c}
	n := 1
	for _, old := range res.Causes {
		if old.Code == CauseHealthcheckFail || old.Code == CausePermissionDenied {
			continue
		}
		for i := range old.Fixes {
			n++
			old.Fixes[i].N = n
		}
		causes = append(causes, old)
	}
	res.Causes, res.Explanation, res.Suggestion, res.Confidence = causes, c.Explanation, c.Fixes[0].Label, c.Confidence
	res.MatchedSignals = append([]Signal{c.Evidence[0]}, res.MatchedSignals...)
	return res, true
}
