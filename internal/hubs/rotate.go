package hubs

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// TokenSlots is the slice of the secrets manager a rotation needs, taken as an
// interface so this package stays off the secrets import graph.
type TokenSlots interface {
	SetValue(ctx context.Context, serviceName, envKey, plaintext string) error
	Resolve(ctx context.Context, serviceName, envKey string) (string, error)
	DeleteAll(ctx context.Context, serviceName string) error
}

// ErrTokenNarrower means the replacement token has less access than the stored one.
var ErrTokenNarrower = errors.New("the new token has fewer rights than the stored one")

// ErrRestoreFailed means a failed rotation could not put the previous token back.
var ErrRestoreFailed = errors.New("the new token is stored but unrecorded; the previous token could not be restored, run a recheck")

// NarrowerError carries the rights the replacement would lose, never a token.
type NarrowerError struct{ Lost []string }

func (e *NarrowerError) Error() string {
	// ref: 6a4307998117
	return ErrTokenNarrower.Error() + ": " + strings.Join(e.Lost, ", ")
}

// Is lets errors.Is match ErrTokenNarrower.
func (e *NarrowerError) Is(target error) bool { return target == ErrTokenNarrower }

// Lost returns the sorted rights present in old and absent from next.
func Lost(old, next []string) []string {
	out := []string{}
	for _, r := range old {
		if !slices.Contains(next, r) && !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	slices.Sort(out)
	return out
}

// Guard refuses a narrower replacement unless the caller allowed it.
func Guard(old, next []string, allow bool) error {
	if allow {
		return nil
	}
	if lost := Lost(old, next); len(lost) > 0 {
		return &NarrowerError{Lost: lost}
	}
	return nil
}

// Rotation describes one token write. Save records the check and Undo, when set,
// restores any extra state Save changed.
type Rotation struct {
	Secrets TokenSlots
	Service string
	Key     string
	Token   string
	Missing func(error) bool
	Save    func(ctx context.Context) error
	Undo    func(ctx context.Context) error
}

// Apply stores the token and records the check. It reports whether a token was
// replaced. On failure the previous token comes back, and the hub is deleted only
// when there was none.
func Apply(ctx context.Context, r Rotation) (bool, error) {
	prev, err := r.Secrets.Resolve(ctx, r.Service, r.Key)
	if err != nil && !r.Missing(err) {
		return false, fmt.Errorf("hubs: read stored token: %w", err)
	}
	had := err == nil && prev != ""
	if err := r.Secrets.SetValue(ctx, r.Service, r.Key, r.Token); err != nil {
		return false, fmt.Errorf("hubs: save token: %w", err)
	}
	saveErr := r.Save(ctx)
	if saveErr == nil {
		return had, nil
	}
	// The rollback must finish even when the save failed because the caller went away.
	ctx = context.WithoutCancel(ctx)
	if !had {
		if err := r.Secrets.DeleteAll(ctx, r.Service); err != nil {
			return false, errors.Join(saveErr, fmt.Errorf("hubs: drop unrecorded token: %w", err))
		}
		return false, saveErr
	}
	if err := r.Secrets.SetValue(ctx, r.Service, r.Key, prev); err != nil {
		// The new token stays stored, so report it as replaced and let the caller recheck.
		return true, errors.Join(saveErr, ErrRestoreFailed, err)
	}
	if r.Undo != nil {
		if err := r.Undo(ctx); err != nil {
			return false, errors.Join(saveErr, fmt.Errorf("hubs: restore hub state: %w", err))
		}
	}
	return false, saveErr
}
