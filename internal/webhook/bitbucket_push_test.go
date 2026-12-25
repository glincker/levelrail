package webhook

import (
	"errors"
	"reflect"
	"testing"
)

func TestParseBitbucketPushEvent(t *testing.T) {
	tests := []struct {
		name    string
		body    string
		want    PushEvent
		wantErr error
	}{
		{
			name: "ordinary push",
			body: `{"push":{"changes":[{"new":{"type":"branch","name":"main","target":{"hash":"abc123"}},"old":{"type":"branch","name":"main","target":{"hash":"def456"}}}]}}`,
			want: PushEvent{Ref: "refs/heads/main", After: "abc123", Before: "def456"},
		},
		{
			name: "new branch push (no old)",
			body: `{"push":{"changes":[{"new":{"type":"branch","name":"feature/x","target":{"hash":"c0ffee"}}}]}}`,
			want: PushEvent{Ref: "refs/heads/feature/x", After: "c0ffee"},
		},
		{
			name: "branch delete (new is null)",
			body: `{"push":{"changes":[{"new":null,"old":{"type":"branch","name":"feature/x","target":{"hash":"def456"}}}]}}`,
			want: PushEvent{Ref: "refs/heads/feature/x", Before: "def456", Deleted: true},
		},
		{
			name:    "no changes",
			body:    `{"push":{"changes":[]}}`,
			wantErr: ErrPushEventFieldsMissing,
		},
		{
			name:    "malformed json",
			body:    `{not json`,
			wantErr: nil, // any non-nil error is fine, checked separately below
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseBitbucketPushEvent([]byte(tt.body))
			if tt.name == "malformed json" {
				if err == nil {
					t.Fatal("ParseBitbucketPushEvent() error = nil, want a decode error")
				}
				return
			}
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("ParseBitbucketPushEvent() error = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseBitbucketPushEvent() error = %v, want nil", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseBitbucketPushEvent() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParsePushEventForProvider(t *testing.T) {
	githubBody := `{"ref":"refs/heads/main","after":"gh123"}`
	bitbucketBody := `{"push":{"changes":[{"new":{"name":"main","target":{"hash":"bb456"}}}]}}`

	t.Run("github event key falls through to ParsePushEvent", func(t *testing.T) {
		got, err := ParsePushEventForProvider([]byte(githubBody), "")
		if err != nil {
			t.Fatalf("ParsePushEventForProvider() error = %v", err)
		}
		if got.After != "gh123" {
			t.Errorf("got = %+v, want the GitHub-shaped payload's after", got)
		}
	})

	t.Run("gitlab shares github's ref/after shape, no event key match", func(t *testing.T) {
		got, err := ParsePushEventForProvider([]byte(githubBody), "Push Hook")
		if err != nil {
			t.Fatalf("ParsePushEventForProvider() error = %v", err)
		}
		if got.After != "gh123" {
			t.Errorf("got = %+v, want the ref/after-shaped payload's after", got)
		}
	})

	t.Run("bitbucket event key routes to the bitbucket parser", func(t *testing.T) {
		got, err := ParsePushEventForProvider([]byte(bitbucketBody), "repo:push")
		if err != nil {
			t.Fatalf("ParsePushEventForProvider() error = %v", err)
		}
		if got.Ref != "refs/heads/main" || got.After != "bb456" {
			t.Errorf("got = %+v, want the normalized bitbucket payload", got)
		}
	})
}

func TestBitbucketTagPush(t *testing.T) {
	const cloud, server = "repo:push", "repo:refs_changed"
	cases := []struct {
		name, key, body, ref, after, tagRef string
		deleted                             bool
	}{
		{"cloud tag", cloud, `{"push":{"changes":[{"old":null,"new":{"type":"tag","name":"v1.0","target":{"hash":"c1"}}}]}}`, "refs/tags/v1.0", "c1", "", false},
		{"cloud tag named like a branch", cloud, `{"push":{"changes":[{"new":{"type":"tag","name":"main","target":{"hash":"c1"}}}]}}`, "refs/tags/main", "c1", "", false},
		{"cloud branch and tag, tag first", cloud, `{"push":{"changes":[{"new":{"type":"tag","name":"v1","target":{"hash":"c1"}}},{"new":{"type":"branch","name":"main","target":{"hash":"c1"}}}]}}`, "refs/heads/main", "c1", "refs/tags/v1", false},
		{"cloud newest tag", cloud, `{"push":{"changes":[{"new":{"type":"tag","name":"v2","target":{"hash":"c2","date":"2026-02-01T00:00:00+00:00"}}},{"new":{"type":"tag","name":"v1","target":{"hash":"c1","date":"2026-01-01T00:00:00+00:00"}}}]}}`, "refs/tags/v2", "c2", "", false},
		{"cloud tag delete", cloud, `{"push":{"changes":[{"new":null,"old":{"type":"tag","name":"v1","target":{"hash":"c1"}}}]}}`, "refs/tags/v1", "", "", true},
		{"server tag", server, `{"changes":[{"ref":{"id":"refs/tags/v1","type":"TAG"},"fromHash":"0000000000000000000000000000000000000000","toHash":"s1","type":"ADD"}]}`, "refs/tags/v1", "s1", "", false},
		{"server branch and tag", server, `{"changes":[{"ref":{"id":"refs/heads/main"},"toHash":"s1","type":"UPDATE"},{"ref":{"id":"refs/tags/v1"},"toHash":"s2","type":"ADD"}]}`, "refs/heads/main", "s1", "refs/tags/v1", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParsePushEventForProvider([]byte(tc.body), tc.key)
			if err != nil {
				t.Fatal(err)
			}
			tagRef := ""
			if got.TagPush != nil {
				tagRef = got.TagPush.Ref
			}
			if got.Ref != tc.ref || got.After != tc.after || got.Deleted != tc.deleted || tagRef != tc.tagRef {
				t.Errorf("got %+v (tag %q)", got, tagRef)
			}
		})
	}
}
