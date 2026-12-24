package secretscan

import "bytes"

// ScanText checks one in-memory file body, line by line, for credentials.
// Path labels the findings. Binary bodies (a NUL in the first bytes) are
// skipped and reported through Result.FilesSkipped.
func ScanText(path string, body []byte, lim Limits) Result {
	// ref: d4b2922c04df
	var res Result
	head := body
	if len(head) > binarySniff {
		head = head[:binarySniff]
	}
	if bytes.IndexByte(head, 0) >= 0 {
		res.FilesSkipped = 1
		return res
	}
	res.FilesScanned = 1
	seen := map[string]bool{}
	// Cut, not bufio.Scanner: one overlong line must not end the scan of the rest.
	for n := 1; len(body) > 0; n++ {
		raw, rest, _ := bytes.Cut(body, []byte("\n"))
		body = rest
		line := string(bytes.TrimSuffix(raw, []byte("\r")))
		if len(line) > maxLineBytes {
			line = line[:maxLineBytes]
		}
		addMatches(&res, seen, lim, line, func(m match) Finding {
			return Finding{RuleID: m.rule, Source: SourceFile, Path: path, Line: n, Fingerprint: Fingerprint(m.rule, m.value)}
		})
		if res.Truncated {
			break
		}
	}
	return res
}
