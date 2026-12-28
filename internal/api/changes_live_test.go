package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// firstPing returns the ping that opens a stream, read before any change message.
func firstPing(t *testing.T, sc *bufio.Scanner) changePing {
	t.Helper()
	ping := false
	for sc.Scan() {
		if sc.Text() == "event: ping" {
			ping = true
			continue
		}
		if data, ok := strings.CutPrefix(sc.Text(), "data: "); ok && ping {
			var p changePing
			if err := json.Unmarshal([]byte(data), &p); err != nil {
				t.Fatalf("decode ping: %v", err)
			}
			return p
		}
	}
	t.Fatalf("stream ended before a ping: %v", sc.Err())
	return changePing{}
}

// TestChangesStream_StoreTopicsHaveAccessRule: every topic published without an app name
// reaches only callers that read the whole topic, never a tenant member.
func TestChangesStream_StoreTopicsHaveAccessRule(t *testing.T) {
	f := newOrgFixture(t)
	tenant := openChangeStream(t, f.rt, f.cookies[store.TeamRoleOwner])
	root := openChangeStream(t, f.rt, f.root)
	var want []string
	for topic := changeTopic(0); topic < changeTopicCount; topic++ {
		f.rt.changes.Publish(topic, "")
		want = append(want, changeTopicNames[topic])
	}
	f.rt.changes.Publish(changeDomains, appA)
	if got := nextChangeTopics(t, tenant); !reflect.DeepEqual(got, []string{"domains"}) {
		t.Errorf("tenant topics = %v, want [domains]", got)
	}
	// The app-named domains publish may reach root as a separate batch, so collect a set.
	seen := map[string]bool{}
	for len(seen) < len(want) {
		for _, n := range nextChangeTopics(t, root) {
			seen[n] = true
		}
	}
	got := make([]string, 0, len(seen))
	for n := range seen {
		got = append(got, n)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("root topics = %v, want %v", got, want)
	}
}

// TestChangesStream_PingNamesLiveTopics: a tenant member is told only the app named topics are
// live, so its lists on other topics keep polling; root is told every topic.
func TestChangesStream_PingNamesLiveTopics(t *testing.T) {
	f := newOrgFixture(t)
	tenant := firstPing(t, openChangeStream(t, f.rt, f.cookies[store.TeamRoleOwner]))
	root := firstPing(t, openChangeStream(t, f.rt, f.root))
	for _, name := range []string{"deploys", "inbox", "backups", "domains", "scheduled_tasks"} {
		for _, topic := range tenant.LiveTopics {
			if topic == name {
				t.Errorf("tenant live topics include %q: %v", name, tenant.LiveTopics)
			}
		}
	}
	if len(root.LiveTopics) != int(changeTopicCount) {
		t.Errorf("root live topics = %v, want all %d", root.LiveTopics, changeTopicCount)
	}
	if root.FallbackMS <= 0 {
		t.Errorf("ping fallback_ms = %d, want a positive default", root.FallbackMS)
	}
}

// TestChangesStream_StoreWriteNudgesOnce: a burst of store writes settles into one nudge.
func TestChangesStream_StoreWriteNudgesOnce(t *testing.T) {
	f := newOrgFixture(t)
	root := openChangeStream(t, f.rt, f.root)
	for range 5 {
		f.rt.NoteStoreChange(store.ChangeDeploys)
	}
	f.rt.NoteInboxChange()
	got := nextChangeTopics(t, root)
	if len(got) == 1 {
		got = append(got, nextChangeTopics(t, root)...)
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"deploys", "inbox"}) {
		t.Errorf("topics = %v, want [deploys inbox]", got)
	}
}

func TestClampSettle(t *testing.T) {
	for in, want := range map[time.Duration]time.Duration{
		0: settleFloor, time.Millisecond: settleFloor, 250 * time.Millisecond: 250 * time.Millisecond,
		time.Hour: settleCeil,
	} {
		if got := clampSettle(in); got != want {
			t.Errorf("clampSettle(%s) = %s, want %s", in, got, want)
		}
	}
}

// TestChangesStream_InboxNeedsWrite: read only callers are not nudged for the inbox topic.
func TestChangesStream_InboxNeedsWrite(t *testing.T) {
	read := changeFilter{abilities: []string{AbilityRead}, scope: &resourceScope{}}
	write := changeFilter{abilities: []string{AbilityRead, AbilityWrite}, scope: &resourceScope{}}
	if read.allowsTopic(changeInbox) || !read.allowsTopic(changeDeploys) {
		t.Errorf("read only caller: inbox must be refused and deploys allowed")
	}
	if !write.allowsTopic(changeInbox) {
		t.Errorf("write caller must be nudged for the inbox")
	}
}

// TestChangesStream_BadSignInStartDoesNotNudge: a start call that fails before a row is saved sends nothing.
func TestChangesStream_BadSignInStartDoesNotNudge(t *testing.T) {
	f := newOrgFixture(t)
	sub, ok := f.rt.changes.subscribe("test:nudge", 8, 4)
	if !ok {
		t.Fatal("subscribe refused")
	}
	defer f.rt.changes.unsubscribe(sub)
	srv := httptest.NewServer(f.rt.Handler())
	defer srv.Close()
	for _, path := range []string{"/api/v1/agents/sign-in/start", "/api/v1/auth/device/start"} {
		resp, err := http.Post(srv.URL+path, "application/json", strings.NewReader("{not json"))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
	}
	select {
	case ev := <-sub.ch:
		t.Fatalf("failed start published topic %s", changeTopicNames[ev.topic])
	case <-time.After(time.Second):
	}
}

// TestChangesStream_MinGapSpacesNudges: a nudge right after another waits out the per topic gap.
func TestChangesStream_MinGapSpacesNudges(t *testing.T) {
	f := newOrgFixture(t)
	sub, _ := f.rt.changes.subscribe("test:gap", 8, 4)
	defer f.rt.changes.unsubscribe(sub)
	f.rt.settle.lastSent[changeInbox].Store(time.Now().UnixNano())
	f.rt.NoteInboxChange()
	select {
	case <-sub.ch:
		t.Fatal("nudge arrived inside the minimum gap")
	case <-time.After(600 * time.Millisecond):
	}
	select {
	case <-sub.ch:
	case <-time.After(2 * time.Second):
		t.Fatal("nudge never arrived after the gap")
	}
}

// TestChangesStream_LoginCodeRequestNudgesInbox: an open approval list hears of a new sign-in code.
func TestChangesStream_LoginCodeRequestNudgesInbox(t *testing.T) {
	h := newCodeHarness(t, false)
	sub, ok := h.rt.changes.subscribe("test:code", 8, 4)
	if !ok {
		t.Fatal("subscribe refused")
	}
	defer h.rt.changes.unsubscribe(sub)
	h.requestCode(codeTestEmail)
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-sub.ch:
			if ev.topic == changeInbox {
				return
			}
		case <-deadline:
			t.Fatal("no inbox nudge after a sign-in code request")
		}
	}
}
