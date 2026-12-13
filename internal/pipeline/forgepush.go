package pipeline

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Forge names recognised from the delivery headers.
const (
	ForgeGitHub = "github"
	ForgeGitLab = "gitlab"
	ForgeGitea  = "gitea"
)

// PushRef is the branch or tag a forge push event moved and the commit it points at.
type PushRef struct {
	Forge  string
	Ref    string
	SHA    string
	Branch string
	Tag    string
}

// ForgeDelivery is what a webhook delivery says about its forge. Push is nil
// when Ignored explains why the event starts nothing.
type ForgeDelivery struct {
	Forge   string
	Push    *PushRef
	Ignored string
}

// ParseForgeDelivery reads the forge headers and push body of a delivery. A
// delivery with no forge header is not a forge event and returns the zero value.
func ParseForgeDelivery(header func(string) string, body []byte) ForgeDelivery {
	// ref: 1dee4ee368f9
	forge, event, wantPush := forgeEvent(header)
	if forge == "" {
		return ForgeDelivery{}
	}
	if !wantPush {
		return ForgeDelivery{Forge: forge, Ignored: fmt.Sprintf("%s %q events do not start runs", forge, event)}
	}
	var p struct {
		Ref         string  `json:"ref"`
		After       string  `json:"after"`
		CheckoutSHA *string `json:"checkout_sha"`
		Deleted     bool    `json:"deleted"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return ForgeDelivery{Forge: forge, Ignored: "push payload is not readable JSON"}
	}
	sha := p.After
	if p.CheckoutSHA != nil && *p.CheckoutSHA != "" {
		sha = *p.CheckoutSHA
	}
	if p.Deleted || strings.Trim(sha, "0") == "" {
		return ForgeDelivery{Forge: forge, Ignored: "the push deleted " + p.Ref}
	}
	out := PushRef{Forge: forge, Ref: p.Ref, SHA: sha}
	switch {
	case strings.HasPrefix(p.Ref, "refs/heads/"):
		out.Branch = strings.TrimPrefix(p.Ref, "refs/heads/")
	case strings.HasPrefix(p.Ref, "refs/tags/"):
		out.Tag = strings.TrimPrefix(p.Ref, "refs/tags/")
	default:
		return ForgeDelivery{Forge: forge, Ignored: fmt.Sprintf("ref %q is not a branch or a tag", p.Ref)}
	}
	return ForgeDelivery{Forge: forge, Push: &out}
}

// forgeEvent names the forge and event of a delivery and whether it is a push.
func forgeEvent(header func(string) string) (forge, event string, push bool) {
	if ev := header("X-Gitea-Event"); ev != "" {
		return ForgeGitea, ev, ev == "push"
	}
	if ev := header("X-Gogs-Event"); ev != "" {
		return ForgeGitea, ev, ev == "push"
	}
	if ev := header("X-Gitlab-Event"); ev != "" {
		return ForgeGitLab, ev, ev == "Push Hook" || ev == "Tag Push Hook"
	}
	if ev := header("X-GitHub-Event"); ev != "" {
		return ForgeGitHub, ev, ev == "push"
	}
	return "", "", false
}

// Accepts applies the trigger's branch and tag filters. With neither set every
// push runs; with either set, a push of a kind that has no filter is skipped.
func (w *WebhookTrigger) Accepts(p PushRef) (bool, string) {
	if w == nil || (len(w.Branches) == 0 && len(w.Tags) == 0) {
		return true, ""
	}
	if p.Tag != "" {
		if len(w.Tags) == 0 {
			return false, fmt.Sprintf("tag %q skipped: on.webhook.tags is not set", p.Tag)
		}
		if !globAny(w.Tags, p.Tag) {
			return false, fmt.Sprintf("tag %q does not match on.webhook.tags %v", p.Tag, []string(w.Tags))
		}
		return true, ""
	}
	if len(w.Branches) == 0 {
		return false, fmt.Sprintf("branch %q skipped: on.webhook.branches is not set", p.Branch)
	}
	if !globAny(w.Branches, p.Branch) {
		return false, fmt.Sprintf("branch %q does not match on.webhook.branches %v", p.Branch, []string(w.Branches))
	}
	return true, ""
}
