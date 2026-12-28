package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestIssueTextMasksSecretsAndBoundsTitle(t *testing.T) {
	title, body := issueText(strings.Repeat("x", 500), []string{"password=hunter2secret"})
	if len([]rune(title)) > issueTitleMax {
		t.Fatalf("title not bounded: %d", len(title))
	}
	if strings.Contains(body, "hunter2secret") {
		t.Fatalf("secret sent out: %q", body)
	}
	if actionItemRef("i1", "a") == actionItemRef("i1", "b") {
		t.Fatal("different items must not share a ref")
	}
}

func TestIssueTextDefusesMentions(t *testing.T) {
	title, body := issueText("ping @alice", []string{"cc @org/team", "also &#64;bob &#x40;carol &commat;dan"})
	for _, live := range []string{"@alice", "@org", "&#64;bob", "&#x40;carol", "&commat;dan"} {
		if strings.Contains(title+"\n"+body, live) {
			t.Errorf("mention %q survived in %q / %q", live, title, body)
		}
	}
}

func TestConfirmAudienceHoldsPublicAndUnknownRepositories(t *testing.T) {
	rt := &Router{logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, tc := range []struct {
		name, query, code string
		private           bool
		err               error
		want              bool
	}{
		{name: "private", private: true, want: true},
		{name: "public", code: "confirm_public_repo"},
		{name: "unknown", err: errors.New("boom"), private: true, code: "confirm_unknown_repo"},
		{name: "public confirmed", query: "?confirm_public=true", want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodPost, "/x"+tc.query, nil)
			target := issueTarget{private: func(context.Context) (bool, error) { return tc.private, tc.err }}
			if got := rt.confirmAudience(w, r, "web", target); got != tc.want {
				t.Fatalf("allowed = %v, want %v", got, tc.want)
			}
			if !tc.want && (w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), tc.code)) {
				t.Fatalf("status %d body %s", w.Code, w.Body.String())
			}
		})
	}
}
