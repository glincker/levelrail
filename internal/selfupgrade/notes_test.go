package selfupgrade

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseBreaking(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []Breaking
	}{
		{name: "empty", body: ""},
		{name: "no breaking section", body: "## Features\n- a thing\n"},
		{
			name: "metadata comment",
			body: "Intro\n<!-- levelrail-upgrade: {\"breaking\":[{\"id\":\"Ingress Ports\",\"summary\":\"Ports move\",\"ack\":true},{\"id\":\"cli-flag\",\"summary\":\"flag renamed\",\"ack\":false}]} -->",
			want: []Breaking{
				{ID: "ingress-ports", Version: "v1.0.0", Summary: "Ports move", RequiresAck: true, Source: SourceMetadata},
				{ID: "cli-flag", Version: "v1.0.0", Summary: "flag renamed", RequiresAck: false, Source: SourceMetadata},
			},
		},
		{
			name: "release-please heading",
			body: "### Features\n* x\n\n### ⚠ BREAKING CHANGES\n\n* drop the old route\n* rename the env var\n\n### Bug Fixes\n* y\n",
			want: []Breaking{
				{ID: stableID("v1.0.0", "drop the old route"), Version: "v1.0.0", Summary: "drop the old route", RequiresAck: true, Source: SourceHeading},
				{ID: stableID("v1.0.0", "rename the env var"), Version: "v1.0.0", Summary: "rename the env var", RequiresAck: true, Source: SourceHeading},
			},
		},
		{
			name: "broken metadata falls back to heading",
			body: "<!-- levelrail-upgrade: {nope} -->\n## Breaking changes\n- one\n",
			want: []Breaking{{ID: stableID("v1.0.0", "one"), Version: "v1.0.0", Summary: "one", RequiresAck: true, Source: SourceHeading}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ParseBreaking("v1.0.0", tt.body)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestBreakingBetweenAndAcks(t *testing.T) {
	rels := []ReleaseNotes{
		{Tag: "v0.6.0", Body: "## Breaking changes\n- six\n"},
		{Tag: "v0.4.0", Body: "## Breaking changes\n- current, not newer\n"},
		{Tag: "v0.5.0", Body: "## Breaking changes\n- five\n"},
		{Tag: "v0.7.0", Body: "## Breaking changes\n- beyond target\n"},
		{Tag: "weird", Body: "## Breaking changes\n- unordered\n"},
	}
	got := BreakingBetween(rels, "v0.4.0", "v0.6.0")
	if len(got) != 2 || got[0].Version != "v0.5.0" || got[1].Version != "v0.6.0" {
		t.Fatalf("got %+v", got)
	}
	missing := MissingAcks(got, []string{got[0].ID})
	if len(missing) != 1 || missing[0].ID != got[1].ID {
		t.Fatalf("missing = %+v", missing)
	}
	if len(MissingAcks(got, []string{got[0].ID, got[1].ID})) != 0 {
		t.Fatal("all acknowledged but still missing")
	}
}

// The block the 2.0.0 release PR body carries; older servers must parse it.
const release200Block = `<!-- levelrail-upgrade: {
 "breaking": [
  {
   "id": "previews-password",
   "ack": true,
   "summary": "Pull request previews and branch deploys ask for a username and password unless the app's saved preview policy turns it off. Update reviewers and automated checks."
  },
  {
   "id": "approval-step-up",
   "ack": true,
   "summary": "Approving or rejecting a deploy in a signed in session asks for a fresh sign in check. API tokens work as before unless they opt in."
  },
  {
   "id": "protected-deletes",
   "ack": true,
   "summary": "Volume wipe, deletes, teardown, restore and import follow protected environment and approval rules. Scripts need an approval path for protected environments."
  },
  {
   "id": "forward-only-schema",
   "ack": true,
   "summary": "Database migrations only go forward. Take a control plane backup first; rolling back needs that backup restored."
  },
  {
   "id": "agent-token-reads",
   "ack": true,
   "summary": "Agent tokens no longer read instance wide routes through the open read list. Re-check them and grant access per project."
  },
  {
   "id": "alert-links",
   "ack": false,
   "summary": "Alert action links work once and not after a restart. Open a fresh link from a new alert."
  },
  {
   "id": "pinned-images",
   "ack": false,
   "summary": "Node agents and helper images pull by pinned digest. Air gapped nodes need those images mirrored."
  },
  {
   "id": "clamped-env-seeds",
   "ack": false,
   "summary": "Environment values that seed settings are clamped to the allowed range. Check Settings for a note."
  },
  {
   "id": "sessions-end",
   "ack": false,
   "summary": "Browser sessions end on upgrade. Sign in again."
  }
 ]
} -->`

func TestParseBreakingRelease200Block(t *testing.T) {
	wantAck := map[string]bool{
		"previews-password":   true,
		"approval-step-up":    true,
		"protected-deletes":   true,
		"forward-only-schema": true,
		"agent-token-reads":   true,
		"alert-links":         false,
		"pinned-images":       false,
		"clamped-env-seeds":   false,
		"sessions-end":        false,
	}
	got := ParseBreaking("v2.0.0", "## Upgrade notes\n\n"+release200Block+"\n")
	if len(got) != len(wantAck) {
		t.Fatalf("got %d changes, want %d: %+v", len(got), len(wantAck), got)
	}
	for _, b := range got {
		ack, ok := wantAck[b.ID]
		if !ok || b.RequiresAck != ack || b.Source != SourceMetadata || b.Summary == "" || strings.HasSuffix(b.Summary, "...") {
			t.Errorf("unexpected change %+v", b)
		}
	}
}
