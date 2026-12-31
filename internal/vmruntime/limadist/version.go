package limadist

import (
	"regexp"
	"slices"
)

// Age says how a found limactl compares with what this CLI needs.
type Age string

// Ages. Unknown never blocks.
const (
	AgeUnknown  Age = "unknown"
	AgeTooOld   Age = "too_old" // below the VM template's minimum: offer the pinned download
	AgeBehind   Age = "behind"  // works, older than the pinned release
	AgeUpToDate Age = "up_to_date"
)

var versionRe = regexp.MustCompile(`(?m)^limactl version v?(\d+\.\d+\.\d+)`)

// JudgeVersion reads `limactl --version` output. minimum is the template's minimum.
func JudgeVersion(output, minimum string) (found string, age Age) {
	// ref: ce301b52b59c
	m := versionRe.FindStringSubmatch(output)
	if m == nil {
		return "", AgeUnknown
	}
	have := parseVersion(m[1])
	switch low := parseVersion(minimum); {
	case have == nil || low == nil:
		return m[1], AgeUnknown
	case slices.Compare(have, low) < 0:
		return m[1], AgeTooOld
	case slices.Compare(have, parseVersion(Version)) < 0:
		return m[1], AgeBehind
	}
	return m[1], AgeUpToDate
}
