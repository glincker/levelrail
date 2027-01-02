package alerting

import (
	"context"
	"log/slog"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/secretmask"
	"github.com/glincker/levelrail/internal/store"
)

// DeployFacts reads what a deploy message says beyond its outcome; *store.DB satisfies it.
type DeployFacts interface {
	ListDeployAttempts(ctx context.Context, serviceName string) ([]store.DeployAttempt, error)
	GetDesiredService(ctx context.Context, name string) (*store.DesiredService, error)
}

const (
	shortCommitLen = 7
	authorMaxRunes = 64
)

// WithDeployFacts fills commit, author, app URL and recovery into outcomes.
func (d *DeployDispatcher) WithDeployFacts(f DeployFacts) *DeployDispatcher {
	// ref: a5f64dea4a4e
	d.facts = f
	return d
}

// fill completes ev from the store; values the caller already set are kept, and lookups that fail add nothing.
func (d *DeployDispatcher) fill(ctx context.Context, resourceID string, ev *DeployOutcome) {
	app, ok := strings.CutPrefix(resourceID, "service:")
	if d.facts == nil || !ok || app == "" {
		return
	}
	if ev.AttemptID != "" {
		attempts, err := store.AttemptHistory(ctx, d.facts, app)
		if err != nil {
			d.logger.Warn("alerting: deploy notification attempt lookup failed",
				slog.String("resource_id", resourceID), slog.String("error", err.Error()))
		}
		fillFromAttempts(ev, attempts)
	}
	ev.Commit, ev.Author = shortCommit(ev.Commit), plainAuthor(ev.Author)
	if ev.URL != "" {
		return
	}
	svc, err := d.facts.GetDesiredService(ctx, app)
	if err != nil || svc == nil {
		return
	}
	for _, domain := range svc.Domains {
		if domain != "" && !strings.Contains(domain, "*") {
			ev.URL = "https://" + domain
			return
		}
	}
}

// fillFromAttempts expects newest first. Recovery comes from the store so it survives a restart.
func fillFromAttempts(ev *DeployOutcome, attempts []store.DeployAttempt) {
	found := false
	for _, a := range attempts {
		if !found {
			if a.ID != ev.AttemptID {
				continue
			}
			found = true
			if ev.Commit == "" {
				ev.Commit = a.CommitSHA
			}
			if ev.Author == "" {
				ev.Author = a.Author
			}
			continue
		}
		switch a.Status {
		case store.DeployAttemptStatusFailed:
			ev.Recovered = ev.Succeeded
			return
		case store.DeployAttemptStatusSucceeded:
			return
		}
	}
}

func shortCommit(sha string) string {
	if len(sha) > shortCommitLen {
		return sha[:shortCommitLen]
	}
	return sha
}

// plainAuthor drops the email part and anything a chat service reads as a mention or link.
func plainAuthor(name string) string {
	name, _, _ = strings.Cut(secretmask.Mask(name), "<")
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune("<>[]()@*`|", r) {
			return -1
		}
		return r
	}, name)
	if runes := []rune(name); len(runes) > authorMaxRunes {
		name = string(runes[:authorMaxRunes])
	}
	return strings.TrimSpace(name)
}

// deployFactLines is the commit, author and app address part of a deploy message.
func deployFactLines(ev DeployOutcome) string {
	var out string
	switch {
	case ev.Commit != "" && ev.Author != "":
		out = "\nCommit: " + ev.Commit + " by " + ev.Author
	case ev.Commit != "":
		out = "\nCommit: " + ev.Commit
	case ev.Author != "":
		out = "\nAuthor: " + ev.Author
	}
	if ev.URL != "" {
		out += "\nApp: " + ev.URL
	}
	return out
}
