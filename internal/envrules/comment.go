package envrules

import "strings"

// StripCommentOnly blanks a raw value (the text after "=") that is only a comment, as in "KEY= # note".
// "KEY=#x" has no space and stays literal.
func StripCommentOnly(raw string) string {
	// ref: 473ffc209e8d
	if raw != "" && (raw[0] == ' ' || raw[0] == '\t') && strings.HasPrefix(strings.TrimSpace(raw), "#") {
		return ""
	}
	return raw
}
