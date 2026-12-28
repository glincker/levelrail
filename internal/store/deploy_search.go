package store

import (
	"encoding/json"
	"strconv"
	"strings"
)

// deploymentRefSQL matches a "which release has this" reference: SHA prefix, "#123" or a
// bare PR number, branch name, or commit message text.
func deploymentRefSQL(ref string) (string, []any) {
	// ref: 59285619f28d
	ref = strings.TrimSpace(ref)
	num, explicitPR := strings.CutPrefix(ref, "#")
	var conds []string
	var args []any
	if pr, err := strconv.Atoi(num); err == nil && pr > 0 {
		n := strconv.Itoa(pr)
		conds = append(conds, "pv.pr_number = ?", "d.commit_message LIKE ?", "d.commit_message LIKE ?")
		args = append(args, pr, "%(#"+n+")%", "%pull request #"+n+" %")
	}
	if !explicitPR {
		esc := likeEscape(ref)
		conds = append(conds, `COALESCE(NULLIF(d.branch, ''), CASE WHEN d.source = 'webhook' THEN g.branch END, '') = ?`,
			`d.commit_message LIKE ? ESCAPE '\'`)
		args = append(args, ref, "%"+esc+"%")
		if isHexPrefix(ref) {
			sha := strings.ToLower(ref)
			// Either side may be the shortened one.
			conds = append(conds, "d.commit_sha LIKE ?", "(length(d.commit_sha) >= 7 AND ? LIKE d.commit_sha || '%')")
			args = append(args, sha+"%", sha)
		}
	}
	if len(conds) == 0 {
		return "0", nil
	}
	return "(" + strings.Join(conds, " OR ") + ")", args
}

// deploymentImagesSQL matches attempts running one of these image refs or digests.
func deploymentImagesSQL(images []string) (string, []any, error) {
	b, err := json.Marshal(images)
	if err != nil {
		return "", nil, err
	}
	const in = " IN (SELECT value FROM json_each(?))"
	return "(d.image" + in + " OR d.image_digest" + in + " OR (instr(d.image, '@') > 0 AND substr(d.image, instr(d.image, '@') + 1)" + in + "))",
		[]any{string(b), string(b), string(b)}, nil
}

func isHexPrefix(s string) bool {
	if len(s) < 4 || len(s) > 40 {
		return false
	}
	return strings.Trim(strings.ToLower(s), "0123456789abcdef") == ""
}
