package main

import (
	"maps"
	"regexp"
	"slices"
	"strings"
)

var loopbackRe = regexp.MustCompile(`(?i)(?:^|[/@(=\s])(?:localhost|127\.0\.0\.1|\[::1\]|::1|host\.docker\.internal)(?::(\d{1,5}))?(?:$|[/):?\s;,])`)

func listenKey(key string) bool {
	// ref: f90c1eb67e22
	switch key {
	case "HOST", "HOSTNAME", "BIND", "LISTEN", "BIND_ADDR", "BIND_ADDRESS", "LISTEN_ADDR", "LISTEN_ADDRESS":
		return true
	}
	return strings.HasSuffix(key, "_BIND") || strings.HasSuffix(key, "_LISTEN_ADDR")
}

// loopbackNote explains an address that means something else inside an app. It never holds the value.
func loopbackNote(key, value string) string {
	m := loopbackRe.FindStringSubmatch(value)
	if m == nil {
		return ""
	}
	if listenKey(key) {
		return "makes the app listen only inside its own container, so it gets no requests; use 0.0.0.0"
	}
	port := ""
	if m[1] != "" {
		port = " (port " + m[1] + ")"
	}
	return "points at this computer" + port + ", but inside an app that address is the app itself; connect a database or use the other server's address"
}

// loopbackNotes is one line per affected name, in name order.
func loopbackNotes(sets ...map[string]string) []string {
	all := map[string]string{}
	for _, s := range sets {
		maps.Copy(all, s)
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(all)) {
		if note := loopbackNote(k, all[k]); note != "" {
			out = append(out, k+" "+note)
		}
	}
	return out
}
