package hubs

import (
	"context"
	"errors"
	"slices"
	"testing"
)

type memSlots struct {
	vals      map[string]string
	failValue string // SetValue of this value fails
	readErr   error
}

var errMissing = errors.New("missing")

func (m *memSlots) SetValue(_ context.Context, s, k, v string) error {
	if m.failValue != "" && v == m.failValue {
		return errors.New("write failed")
	}
	m.vals[s+"/"+k] = v
	return nil
}

func (m *memSlots) Resolve(_ context.Context, s, k string) (string, error) {
	if m.readErr != nil {
		return "", m.readErr
	}
	if v, ok := m.vals[s+"/"+k]; ok {
		return v, nil
	}
	return "", errMissing
}

func (m *memSlots) DeleteAll(_ context.Context, s string) error {
	for k := range m.vals {
		if len(k) > len(s) && k[:len(s)+1] == s+"/" {
			delete(m.vals, k)
		}
	}
	return nil
}

func TestRotationGuardAndApply(t *testing.T) {
	cases := []struct {
		name      string
		old, next []string
		allow     bool
		wantLost  []string
	}{
		{"wider", []string{"a"}, []string{"a", "b"}, false, nil},
		{"equal", []string{"a", "b"}, []string{"b", "a"}, false, nil},
		{"narrower refused", []string{"a", "b"}, []string{"a"}, false, []string{"b"}},
		{"narrower allowed", []string{"a", "b"}, []string{"a"}, true, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := Guard(c.old, c.next, c.allow)
			var ne *NarrowerError
			if len(c.wantLost) == 0 {
				if err != nil {
					t.Fatalf("unexpected error %v", err)
				}
				return
			}
			if !errors.Is(err, ErrTokenNarrower) || !errors.As(err, &ne) || !slices.Equal(ne.Lost, c.wantLost) {
				t.Fatalf("got %v want lost %v", err, c.wantLost)
			}
		})
	}

	run := func(vals map[string]string, saveErr error) (bool, *memSlots, error) {
		m := &memSlots{vals: vals}
		rotated, err := Apply(context.Background(), Rotation{Secrets: m, Service: "svc", Key: "token", Token: "new",
			Missing: func(e error) bool { return errors.Is(e, errMissing) },
			Save: func(ctx context.Context) error {
				if saveErr == nil {
					return m.SetValue(ctx, "svc", "check", "ok")
				}
				return saveErr
			}})
		return rotated, m, err
	}
	boom := errors.New("boom")

	if rotated, m, err := run(map[string]string{"svc/token": "old"}, nil); err != nil || !rotated || m.vals["svc/token"] != "new" {
		t.Fatalf("rotate: %v %v %v", rotated, err, m.vals)
	}
	if rotated, m, err := run(map[string]string{}, nil); err != nil || rotated || m.vals["svc/token"] != "new" {
		t.Fatalf("first connect: %v %v %v", rotated, err, m.vals)
	}
	if _, m, err := run(map[string]string{"svc/token": "old", "svc/check": "keep"}, boom); !errors.Is(err, boom) || m.vals["svc/token"] != "old" || m.vals["svc/check"] != "keep" {
		t.Fatalf("failed rotation must keep the old token: %v %v", err, m.vals)
	}
	if _, m, err := run(map[string]string{}, boom); !errors.Is(err, boom) || len(m.vals) != 0 {
		t.Fatalf("failed first connect must leave nothing: %v %v", err, m.vals)
	}

	// An unreadable stored token stops the rotation instead of counting as absent.
	unreadable := &memSlots{vals: map[string]string{"svc/token": "old"}, readErr: boom}
	if _, err := Apply(context.Background(), Rotation{Secrets: unreadable, Service: "svc", Key: "token", Token: "new",
		Missing: func(e error) bool { return errors.Is(e, errMissing) },
		Save:    func(context.Context) error { return nil }}); err == nil || unreadable.vals["svc/token"] != "old" {
		t.Fatalf("unreadable previous token: %v %v", err, unreadable.vals)
	}
	// A failed restore reports the new token as stored and surfaces both errors.
	stuck := &memSlots{vals: map[string]string{"svc/token": "old"}, failValue: "old"}
	undoErr := errors.New("undo")
	rotated, err := Apply(context.Background(), Rotation{Secrets: stuck, Service: "svc", Key: "token", Token: "new",
		Missing: func(e error) bool { return errors.Is(e, errMissing) },
		Save:    func(context.Context) error { return boom },
		Undo:    func(context.Context) error { return undoErr }})
	if !rotated || !errors.Is(err, boom) || !errors.Is(err, ErrRestoreFailed) || stuck.vals["svc/token"] != "new" {
		t.Fatalf("failed restore: %v %v %v", rotated, err, stuck.vals)
	}
	// A failing undo after a good restore is reported, not dropped.
	m := &memSlots{vals: map[string]string{"svc/token": "old"}}
	if _, err := Apply(context.Background(), Rotation{Secrets: m, Service: "svc", Key: "token", Token: "new",
		Missing: func(e error) bool { return errors.Is(e, errMissing) },
		Save:    func(context.Context) error { return boom },
		Undo:    func(context.Context) error { return undoErr }}); !errors.Is(err, undoErr) || m.vals["svc/token"] != "old" {
		t.Fatalf("undo error: %v %v", err, m.vals)
	}
}
