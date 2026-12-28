package alerting

import "testing"

func TestAppContextSuffix(t *testing.T) {
	ev := Event{Owner: "platform team", AppLinks: []string{"Runbook: https://wiki.example.com/web"}}
	want := "\nOwner: platform team\nRunbook: https://wiki.example.com/web"
	if got := appContextSuffix(ev); got != want {
		t.Errorf("appContextSuffix = %q, want %q", got, want)
	}
	ev.Resolved = true
	if got := appContextSuffix(ev); got != "" {
		t.Errorf("resolved appContextSuffix = %q, want empty", got)
	}
}
