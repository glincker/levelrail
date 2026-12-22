package main

import (
	"regexp"
	"strings"

	"github.com/glincker/levelrail/plugins/internal/pluginkit"
)

const permissionCap = 200

var (
	codeShape    = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	actionShape  = regexp.MustCompile(`\b(cvm|cbs|vpc|tat|finance|cos):([A-Z][A-Za-z0-9]{2,63})\b`)
	accountDigit = regexp.MustCompile(`\d{8,20}`)
)

// managedPolicy maps a CAM service prefix to the preset policy that grants it.
var managedPolicy = map[string]string{
	"cvm": "QcloudCVMFullAccess", "cbs": "QcloudCBSReadOnlyAccess", "vpc": "QcloudVPCFullAccess", "tat": "QcloudTATFullAccess",
	"finance": "QcloudFinanceFullAccess", "cos": "QcloudCOSFullAccess",
}

// camPrefix is the CAM name of a service whose API host differs from it.
var camPrefix = map[string]string{svcBilling: "finance"}

// permissionText builds the message for a denied call. The action CAM names wins, else the one sent.
// Only the code and the action are copied from the answer, so no id or secret can ride along.
func permissionText(c creds, e apiErr, service, action string) string {
	out := "the Tencent Cloud key lacks the permission this call needs"
	if codeShape.MatchString(e.Code) {
		out += " (" + e.Code + ")"
	}
	prefix := service
	if p, ok := camPrefix[service]; ok {
		prefix = p
	}
	if m := actionShape.FindStringSubmatch(e.Message); m != nil {
		prefix, action = m[1], m[2]
	}
	if prefix != "" && action != "" {
		full := prefix + ":" + action
		out += ": missing " + full
		if p, ok := managedPolicy[prefix]; ok {
			out += ". Attach " + p + " to this CAM user, or grant it"
		}
	}
	out = accountDigit.ReplaceAllString(pluginkit.Redact(strings.TrimSpace(out), c.secrets()...), "****")
	return pluginkit.Truncate(out, permissionCap)
}
