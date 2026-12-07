package api

import (
	"strconv"
	"testing"
)

func TestOAuthReturnPerClientCapEvictsOwnOldest(t *testing.T) {
	s := newOAuthStateStore()
	s.keepReturn("other", "192.0.2.2", "/apps")
	for i := range oauthMaxReturnsPerClient + 5 {
		s.keepReturn("s"+strconv.Itoa(i), "192.0.2.1", "/x")
	}
	if got := len(s.returns); got != oauthMaxReturnsPerClient+1 {
		t.Fatalf("entries = %d", got)
	}
	if got := s.takeReturn("other"); got != "/apps" {
		t.Fatalf("another client's return = %q", got)
	}
	if got := s.takeReturn("s" + strconv.Itoa(oauthMaxReturnsPerClient+4)); got != "/x" {
		t.Fatalf("newest return = %q", got)
	}
}

func TestOAuthReturnFullStoreKeepsAccepting(t *testing.T) {
	s := newOAuthStateStore()
	for i := range oauthMaxReturns {
		s.keepReturn("s"+strconv.Itoa(i), "c"+strconv.Itoa(i), "/x")
	}
	s.keepReturn("late", "192.0.2.9", "/apps")
	if got := s.takeReturn("late"); got != "/apps" {
		t.Fatalf("late return = %q", got)
	}
}
