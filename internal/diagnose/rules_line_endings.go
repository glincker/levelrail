package diagnose

import "regexp"

// The carriage return shows up as ^M, as a literal \r or as the raw byte.
var lineEndingsRe = regexp.MustCompile(`\^M: bad interpreter|\r: bad interpreter|env: ['‘]?[\w./-]+(?:\\r|\r)`)

func ruleLineEndings(_ Input, lines []line) *Cause {
	// ref: 9f49a1114641
	l, _, ok := firstMatch(lines, lineEndingsRe)
	if !ok {
		return nil
	}
	return &Cause{
		Code:        CauseScriptLineEndings,
		Title:       "A script has Windows line endings",
		Explanation: "A script was saved with CRLF line endings, so Linux looks for an interpreter whose name ends in a carriage return.",
		Confidence:  ConfidenceHigh,
		Evidence:    []Signal{evidence(l)},
		Fixes: []Fix{{
			Label: "Save the script with LF line endings",
			Kind:  FixManual,
			Hint:  "Convert the script to LF (for example with `dos2unix`), add `*.sh text eol=lf` to .gitattributes, commit and deploy again.",
		}},
	}
}
