package domainmove

import "testing"

func TestMapHostWholeLabels(t *testing.T) {
	cases := map[string]string{
		"old.com":     "new.io",
		"API.old.com": "api.new.io",
		"notold.com":  "",
		"old.com.au":  "",
		"old.com.":    "new.io",
	}
	for host, want := range cases {
		got, ok := MapHost(host, "old.com", "new.io")
		if got != want || ok != (want != "") {
			t.Errorf("MapHost(%q) = %q, %v; want %q", host, got, ok, want)
		}
	}
	for _, bad := range [][2]string{{"old.com", "old.com"}, {"old.com", "a.old.com"}, {"*.old.com", "new.io"}, {"lan", "new.io"}} {
		if Validate(bad[0], bad[1]) == nil {
			t.Errorf("Validate(%v) = nil", bad)
		}
	}
}

func TestRewriteAndHoldRedirect(t *testing.T) {
	pairs := []Pair{{"old.com", "new.io"}, {"api.old.com", "api.new.io"}}
	out, replaced, _ := Rewrite("https://api.old.com,https://old.com,https://db.old.com", pairs)
	if out != "https://api.new.io,https://new.io,https://db.old.com" || len(replaced) != 2 {
		t.Errorf("Rewrite = %q, %v", out, replaced)
	}
	host := HostState{HostPlan: HostPlan{App: "web", Old: "api.old.com"}}
	blocked := AppState{AppPlan: AppPlan{App: "worker", Refs: []string{"api.old.com"}}, State: StateBlocked}
	done := AppState{AppPlan: AppPlan{App: "web"}, State: StateDone}
	if !HoldRedirect(host, []AppState{done, blocked}) || HoldRedirect(host, []AppState{done}) {
		t.Error("an app that still names the old host must hold its redirect")
	}
}
