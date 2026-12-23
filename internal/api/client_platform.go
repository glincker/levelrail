package api

import (
	"regexp"

	"github.com/glincker/levelrail/internal/store"
)

// Only known words and a bounded version pass, so the header itself is never stored.
var clientPlatformPattern = regexp.MustCompile(`^(?:` +
	regexp.QuoteMeta(cliUserAgentPrefix) + `|` + regexp.QuoteMeta(mcpUserAgentPrefix) +
	`)([0-9A-Za-z.+_-]{1,40}) \((darwin|windows|linux|freebsd)/(amd64|arm64|arm|386)\)`)

// clientPlatformFromUserAgent reads a self-reported platform; display only, never authorization.
func clientPlatformFromUserAgent(userAgent string) store.ClientPlatform {
	// ref: 55e974f4113a
	m := clientPlatformPattern.FindStringSubmatch(userAgent)
	if m == nil {
		return store.ClientPlatform{}
	}
	return store.ClientPlatform{Version: m[1], OS: m[2], Arch: m[3]}
}
