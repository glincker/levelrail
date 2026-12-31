package macosrt

import (
	"strings"
)

// SystemProxy is the macOS network proxy, which command line tools do not read by themselves.
type SystemProxy struct {
	HTTP, HTTPS string // host:port, empty when off
	Script      bool   // an automatic proxy script is on
	Exceptions  []string
}

// ParseSystemProxy reads the output of "scutil --proxy".
func ParseSystemProxy(out string) SystemProxy {
	// ref: 7ff3028dd47b
	v := map[string]string{}
	var p SystemProxy
	inList := false
	for _, line := range strings.Split(out, "\n") {
		key, val, ok := strings.Cut(strings.TrimSpace(line), " : ")
		switch {
		case ok && key == "ExceptionsList":
			inList = true
		case inList && strings.TrimSpace(line) == "}":
			inList = false
		case inList && ok:
			p.Exceptions = append(p.Exceptions, val)
		case ok:
			v[key] = val
		}
	}
	addr := func(prefix string) string {
		if v[prefix+"Enable"] != "1" || v[prefix+"Proxy"] == "" {
			return ""
		}
		host := v[prefix+"Proxy"]
		// Anything before an @ would be a credential.
		host = host[strings.LastIndex(host, "@")+1:]
		if port := v[prefix+"Port"]; port != "" {
			host += ":" + port
		}
		return host
	}
	p.HTTP, p.HTTPS = addr("HTTP"), addr("HTTPS")
	p.Script = v["ProxyAutoConfigEnable"] == "1"
	return p
}

// Bypasses reports whether the exception list sends this host direct.
func (p SystemProxy) Bypasses(host string) bool {
	host = strings.ToLower(host)
	for _, e := range p.Exceptions {
		e = strings.ToLower(e)
		if suffix, ok := strings.CutPrefix(e, "*"); ok && strings.HasSuffix(host, suffix) {
			return true
		}
		if e == host {
			return true
		}
	}
	return false
}
