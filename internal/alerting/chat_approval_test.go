package alerting

import (
	"strings"
	"testing"
)

func TestApprovalPayloadsNameComposeFileAndProfiles(t *testing.T) {
	info := ApprovalRequestInfo{ApprovalID: "apr_1", ServiceName: "stack", Image: "stack:abc", RequestedBy: "git",
		ComposePath: "docker/`<!channel>.yml", ProfilesChange: "none -> jobs\nRequested by admin"}
	slack, discord := buildSlackApprovalPayload(info).Text, buildDiscordApprovalPayload(info).Content
	if !strings.Contains(slack, "\nCompose file: `docker/'&lt;!channel&gt;.yml`\nProfiles: `none -&gt; jobs Requested by admin`") {
		t.Errorf("slack text = %q", slack)
	}
	if !strings.Contains(discord, "\nCompose file: `docker/'<!channel>.yml`\nProfiles: `none -> jobs Requested by admin`") {
		t.Errorf("discord text = %q", discord)
	}
	info.ComposePath, info.ProfilesChange = "", ""
	if text := buildSlackApprovalPayload(info).Text; strings.Contains(text, "Compose") || strings.Contains(text, "Profiles") {
		t.Errorf("a plain deploy = %q", text)
	}
}
