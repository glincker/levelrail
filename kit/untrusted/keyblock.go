package untrusted

import (
	"regexp"
	"strings"
)

const keyLabel = `[A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----`

var (
	keyBlock = regexp.MustCompile(`(?s)-----BEGIN ` + keyLabel + `.*?-----END ` + keyLabel)
	keyBegin = regexp.MustCompile(`-----BEGIN ` + keyLabel)
	keyEnd   = regexp.MustCompile(`-----END ` + keyLabel)
	// A log prefix may precede the body, so only the last field of a line is tested.
	keyBody   = regexp.MustCompile(`(?:^|[ \t])[A-Za-z0-9+/]{16,}={0,2}[ \t]*$`)
	keyTail   = regexp.MustCompile(`(?:^|[ \t])=?[A-Za-z0-9+/]+={0,2}[ \t]*$`)
	keyHeader = regexp.MustCompile(`(?:^|[ \t])(?:Version|Comment|Charset|MessageID|Hash|Proc-Type|DEK-Info):|^[ \t]*$`)
)

// keyTailLines is how many short lines (last body line, PGP checksum) may precede an END marker.
const keyTailLines = 2

// RedactKeyBlocks masks PEM and PGP private keys across lines, including text
// that was cut so that only the start or the end of a key is present.
func RedactKeyBlocks(s string) string {
	if !strings.Contains(s, "PRIVATE KEY") {
		return s
	}
	s = keyBlock.ReplaceAllString(s, Redacted)
	for {
		loc := keyEnd.FindStringIndex(s)
		if loc == nil || keyBegin.MatchString(s[:loc[0]]) {
			return redactOpenKey(s)
		}
		s = redactKeyEnd(s, loc)
	}
}

// redactKeyEnd drops an END marker with no BEGIN, plus the body lines above it.
func redactKeyEnd(s string, loc []int) string {
	lines := strings.Split(s[:loc[0]], "\n")
	keep := len(lines) - 1
	for n := 0; keep > 0; n++ {
		l := lines[keep-1]
		if !keyBody.MatchString(l) && (n >= keyTailLines || !keyTail.MatchString(l)) {
			break
		}
		keep--
	}
	head := strings.Join(lines[:keep], "\n")
	if keep > 0 {
		head += "\n"
	}
	return head + Redacted + s[loc[1]:]
}

// redactOpenKey masks to the end of text after a BEGIN marker that is followed
// by key material; a marker merely quoted in a message loses only itself.
func redactOpenKey(s string) string {
	for {
		loc := keyBegin.FindStringIndex(s)
		if loc == nil {
			return s
		}
		same, after, _ := strings.Cut(s[loc[1]:], "\n")
		material := len(strings.TrimSpace(same)) >= 16
		for _, l := range strings.Split(after, "\n") {
			if !keyHeader.MatchString(l) {
				material = material || keyBody.MatchString(l)
				break
			}
		}
		if material {
			return s[:loc[0]] + Redacted
		}
		s = s[:loc[0]] + Redacted + s[loc[1]:]
	}
}
