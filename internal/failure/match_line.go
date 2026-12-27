package failure

import "strings"

// MatchedLine returns the last line that made the class of code match, and the
// words that matched. Both are empty when no pattern of that class is present.
// The line is returned unredacted: the caller masks it before showing it.
func MatchedLine(code string, lines []string) (line, words string) {
	// ref: 7e0cab27a346
	cl := classByCode(code)
	if cl == nil {
		return "", ""
	}
	for _, p := range cl.patterns {
		for i := len(lines) - 1; i >= 0; i-- {
			low := strings.ToLower(ansiRe.ReplaceAllString(lines[i], ""))
			if len(cl.scoped([]string{low})) > 0 && strings.Contains(low, p) {
				return lines[i], p
			}
		}
	}
	return "", ""
}
