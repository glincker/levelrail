package main

import (
	"net"
	"net/url"
	"strings"
)

// urlOrigin is scheme://host:port with default ports filled in, empty when raw is not an http URL.
func urlOrigin(raw string) string {
	// ref: 6301b737b718
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return ""
	}
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	switch {
	case scheme != "http" && scheme != "https":
		return ""
	case port == "" && scheme == "http":
		port = "80"
	case port == "":
		port = "443"
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func sameOrigin(a, b string) bool {
	o := urlOrigin(a)
	return o != "" && o == urlOrigin(b)
}

// displayHost names the server without any userinfo, path or query a config file put in the URL.
func displayHost(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return "an unreadable address"
}

func plainHTTPRemote(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return true
	}
	if strings.EqualFold(u.Scheme, "https") {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return !strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback())
}

type verifyTarget struct {
	apiURL string
	// foreign marks a URL that only a config file vouches for; it never receives a token.
	foreign bool
}

func resolveVerifyTarget(configURL string, in mcpVerifyInput) verifyTarget {
	if in.apiURL != "" {
		return verifyTarget{apiURL: in.apiURL}
	}
	own := resolveAPIURL("", in.lookupEnv, in.prog, in.profile)
	if configURL == "" {
		return verifyTarget{apiURL: own}
	}
	return verifyTarget{apiURL: configURL, foreign: !sameOrigin(configURL, own) && !sameOrigin(configURL, savedAPIURL(in))}
}

func savedAPIURL(in mcpVerifyInput) string {
	creds, err := readCredentialsFile(in.prog, in.profile)
	if err != nil {
		return ""
	}
	return creds.APIURL
}

// verifyToken picks the token that may be sent to apiURL: explicit ones, or the saved login for its own server.
func verifyToken(apiURL string, in mcpVerifyInput) (token string, fromLogin bool) {
	if in.token != "" {
		return resolveToken(in.token, in.lookupEnv, in.prog, in.profile), false
	}
	if v, ok := in.lookupEnv(envAPIToken); ok && v != "" {
		return resolveToken("", in.lookupEnv, in.prog, in.profile), false
	}
	saved := savedAPIURL(in)
	if saved == "" {
		saved = defaultAPIURL
	}
	if !sameOrigin(apiURL, saved) {
		return "", false
	}
	return resolveToken("", in.lookupEnv, in.prog, in.profile), true
}
