package repofix

import (
	"regexp"
	"strings"
)

// CodeAllowedHosts adds a refused domain to the framework's allowed hosts.
const CodeAllowedHosts = "allowed_hosts"

const railsProduction = "config/environments/production.rb"

var (
	safeHostRe = regexp.MustCompile(`^[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+$`)
	// Only a single-line literal list is edited; anything computed is left to the user.
	djangoHostsRe     = regexp.MustCompile(`(?m)^(ALLOWED_HOSTS[ \t]*=[ \t]*\[)([^\]\r\n#]*)(\])`)
	djangoSettingsRe  = regexp.MustCompile(`DJANGO_SETTINGS_MODULE['"],\s*['"]([A-Za-z_][A-Za-z0-9_.]*)['"]`)
	railsClosingEndRe = regexp.MustCompile(`(?m)^end[ \t]*\r?$`)
)

func planAllowedHosts(src Source, ev Evidence, read Reader) (*Fix, error) {
	// ref: 2fa109ad50e7
	if !safeHostRe.MatchString(ev.RejectedHost) {
		return nil, nil
	}
	switch ev.Framework {
	case "rails":
		return planRailsHost(src, ev.RejectedHost, read)
	case "django":
		return planDjangoHost(src, ev.RejectedHost, read)
	}
	return nil, nil
}

func hostFix(p, host, before, after string) *Fix {
	return &Fix{Code: CodeAllowedHosts, Path: p, Title: "Allow " + host, Before: before, After: after}
}

func planRailsHost(src Source, host string, read Reader) (*Fix, error) {
	p := inBase(src, railsProduction)
	before, ok, err := read(p)
	if err != nil || !ok || strings.Contains(before, `"`+host+`"`) {
		return nil, err
	}
	ends := railsClosingEndRe.FindAllStringIndex(before, -1)
	if len(ends) == 0 {
		return nil, nil
	}
	at := ends[len(ends)-1][0]
	return hostFix(p, host, before, before[:at]+"  config.hosts << \""+host+"\"\n"+before[at:]), nil
}

func planDjangoHost(src Source, host string, read Reader) (*Fix, error) {
	manage, ok, err := read(inBase(src, "manage.py"))
	if err != nil || !ok {
		return nil, err
	}
	m := djangoSettingsRe.FindStringSubmatch(manage)
	if m == nil {
		return nil, nil
	}
	p := inBase(src, strings.ReplaceAll(m[1], ".", "/")+".py")
	before, ok, err := read(p)
	if err != nil || !ok {
		return nil, err
	}
	loc := djangoHostsRe.FindStringSubmatchIndex(before)
	if loc == nil {
		return nil, nil
	}
	list := strings.TrimRight(before[loc[4]:loc[5]], " \t,")
	if strings.Contains(list, "'"+host+"'") || strings.Contains(list, `"`+host+`"`) {
		return nil, nil
	}
	if list != "" {
		list += ", "
	}
	return hostFix(p, host, before, before[:loc[4]]+list+"'"+host+"'"+before[loc[5]:]), nil
}
