package main

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const permissionCap = 200

var (
	codeShape    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	actionShape  = regexp.MustCompile(`\b([a-z][a-z0-9-]{1,20}):([A-Z][A-Za-z0-9]{2,63})\b`)
	resourceARN  = regexp.MustCompile(`acs:([a-z][a-z0-9-]*):[A-Za-z0-9-]*:\d*:([A-Za-z][A-Za-z0-9_-]*)`)
	accountDigit = regexp.MustCompile(`\d{10,20}`)
)

// managedPolicy maps a service prefix to the Alibaba system policy that grants it.
var managedPolicy = map[string]string{
	"ecs": "AliyunECSFullAccess", "vpc": "AliyunVPCFullAccess", "oss": "AliyunOSSFullAccess",
	"slb": "AliyunSLBFullAccess", "alb": "AliyunALBFullAccess", "rds": "AliyunRDSFullAccess",
	"ram": "AliyunRAMReadOnlyAccess", "kms": "AliyunKMSFullAccess", "dns": "AliyunDNSFullAccess",
	"alidns": "AliyunDNSFullAccess", "bss": "AliyunBSSReadOnlyAccess", "cs": "AliyunCSFullAccess", "ecs-snapshot": "AliyunECSFullAccess",
}

func permissionCode(code string) bool {
	return strings.HasPrefix(code, "Forbidden") || strings.HasPrefix(code, "NoPermission") ||
		strings.HasPrefix(code, "NotAuthorized") || code == "PermissionDenied"
}

// permissionText builds the user message for an authorization failure. Alibaba names the missing
// RAM action in the message, so we keep it and add the policy that grants it. Unknown shapes
// fall back to the generic text.
func permissionText(c creds, e apiErr) string {
	const generic = "the Alibaba Cloud key lacks the permission this call needs"
	secrets := c.secrets()
	code := ""
	if codeShape.MatchString(e.Code) {
		code = pluginkit.Redact(e.Code, secrets...)
	}
	msg := pluginkit.Redact(strings.Join(strings.Fields(e.Message), " "), secrets...)
	out := generic
	if code != "" {
		out += " (" + code + ")"
	}
	m := actionShape.FindStringSubmatch(msg)
	if m == nil {
		return capText(out)
	}
	svc, action := m[1], m[1]+":"+m[2]
	out += ": missing " + action
	if r := resourceARN.FindStringSubmatch(msg); r != nil {
		out += " on " + r[2]
	}
	if p, ok := managedPolicy[svc]; ok {
		out += fmt.Sprintf(". Attach the %s policy to this RAM user, or grant %s", p, action)
	} else {
		out += ". Grant " + action + " to this RAM user"
	}
	return capText(accountDigit.ReplaceAllString(out, "****"))
}

func capText(s string) string { return pluginkit.Truncate(s, permissionCap) }
