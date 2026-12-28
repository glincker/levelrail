package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"sync"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/clistyle"
)

// structuredOutput is set by parseAPIFlags for machine formats, which stay free of chatter.
var structuredOutput bool

// serverBanner names the target once, before the first request that changes something.
func serverBanner(apiURL, profile string) apiclient.Option {
	// ref: 4abd4b860614
	var once sync.Once
	return apiclient.WithWriteNotice(func() {
		once.Do(func() {
			if structuredOutput || !stdoutIsTerminal(os.Stdout) {
				return
			}
			style, _ := outputStyler(os.Stderr)
			writeServerBanner(os.Stderr, style, apiURL, profile)
		})
	})
}

// writeServerBanner stays silent without colour, which covers pipes, NO_COLOR and CI.
func writeServerBanner(w io.Writer, style clistyle.Styler, apiURL, profile string) {
	if style.Mode() == clistyle.ModeNone {
		return
	}
	_, _ = fmt.Fprintln(w, style.Muted("server: "+bannerURL(apiURL)+"  profile: "+profile))
}

// bannerURL drops userinfo, query and fragment, any of which can carry a secret.
func bannerURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(unreadable URL)"
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}
