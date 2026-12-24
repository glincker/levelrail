package attention

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCommandFor(t *testing.T) {
	t.Parallel()
	items := Build(Input{Failed: []apiclient.FailedDeployResource{{DeployAttemptResource: apiclient.DeployAttemptResource{ServiceName: "api"}}}})
	if len(items) != 1 || !strings.HasSuffix(items[0].Command, " attention fix deploy:api") {
		t.Fatalf("items = %+v", items)
	}
	for _, tc := range []struct{ kind, subject, suffix string }{
		{KindBackupOverdue, "pg", " attention fix backup_overdue:pg"},
		{"doctor", "a 'b'; rm", ` attention fix 'doctor:a '\''b'\''; rm'`},
		{KindInvites, "x", ""},
		{"app", "a\nb", ""},
	} {
		got := commandFor(newItem(Warning, tc.kind, tc.subject, ""))
		if (tc.suffix == "") != (got == "") || !strings.HasSuffix(got, tc.suffix) {
			t.Errorf("commandFor(%s, %q) = %q", tc.kind, tc.subject, got)
		}
	}
}
