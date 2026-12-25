package jobhealth

import (
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/deploysafety"
)

// oomMessage is what the shared exit classifier writes for a kill the runtime reported.
var oomMessage = deploysafety.ClassifyExit(deploysafety.WorkloadJob, "", deploysafety.ExitObservation{OOMKilled: true}).Message

const limitPrefix, limitSuffix = " (limit ", " MB)"

// KillMessage adds the job's own memory limit to a kill message, so a later raise can tell older kills apart.
func KillMessage(msg string, limitMB int) string {
	// ref: 6417fe0e3944
	if limitMB <= 0 {
		return msg
	}
	return msg + limitPrefix + strconv.Itoa(limitMB) + limitSuffix
}

// killLimit reads a run message: whether it reports a memory kill, and the limit then in force, 0 if not recorded.
func killLimit(msg string) (killed bool, limitMB int) {
	_, rest, killed := strings.Cut(msg, oomMessage)
	if !killed {
		return false, 0
	}
	if number, found := strings.CutPrefix(rest, limitPrefix); found {
		number, _, _ = strings.Cut(number, limitSuffix)
		limitMB, _ = strconv.Atoi(number)
	}
	return true, limitMB
}
