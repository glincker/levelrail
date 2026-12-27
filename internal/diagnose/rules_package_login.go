package diagnose

import (
	"fmt"
	"net/url"
	"regexp"
)

// CausePackageLoginRefused is a build refused by a private npm or Python registry.
const CausePackageLoginRefused = "PACKAGE_LOGIN_REFUSED"

// The /simple path keeps generic HTTP client errors tied to a Python package index.
var packageLoginRes = []*regexp.Regexp{
	regexp.MustCompile(`npm (?:ERR!|error) 40[13] (?:Unauthorized|Forbidden)\b.*?(https?://[^\s'"]+)`),
	regexp.MustCompile(`ERR_PNPM_FETCH_40[13]\b.*?(https?://[^\s'"]+)`),
	regexp.MustCompile(`(https?://[^\s'"\\]+): Request failed \\?"40[13]`),
	regexp.MustCompile(`40[13] Error, Credentials not correct for (https?://[^\s'"]+)`),
	regexp.MustCompile(`40[13] Client Error: (?:Unauthorized|Forbidden) for url: (https?://[^\s'"]*/simple[^\s'"]*)`),
	regexp.MustCompile(`40[13] (?:Unauthorized|Forbidden)\) for url \((https?://[^\s)]*/simple[^\s)]*)\)`),
}

func rulePackageLogin(in Input, lines []line) *Cause {
	// ref: 1df90d3836f6
	if !in.Facts.BuildFailed {
		return nil
	}
	for _, l := range lines {
		for _, re := range packageLoginRes {
			m := re.FindStringSubmatch(l.text)
			if m == nil {
				continue
			}
			u, err := url.Parse(m[1])
			if err != nil || u.Host == "" {
				continue
			}
			return &Cause{
				Code:        CausePackageLoginRefused,
				Title:       "A private package registry refused the build",
				Explanation: fmt.Sprintf("The build asked %s for a package and was refused, so its login is missing, wrong or expired.", u.Host),
				Confidence:  ConfidenceHigh,
				// Rebuilt from the host: the raw line can carry a token or user info.
				Evidence: []Signal{{Source: l.source, Excerpt: "Login refused by " + u.Host}},
				Fixes: []Fix{{
					Label:    "Add the login for " + u.Host,
					Kind:     FixManual,
					Hint:     "Add it under Package registries in the registry credentials settings, then deploy again.",
					Redeploy: true,
				}},
			}
		}
	}
	return nil
}
