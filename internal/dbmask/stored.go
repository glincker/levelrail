package dbmask

import (
	"encoding/json"
	"fmt"

	"github.com/glincker/levelrail/internal/store"
)

const (
	storedFake      = "fake"
	storedFakeEmail = "email"
	storedFakeName  = "name"
	// fixed shares the fake kind: the released table CHECK has no fixed kind, and widening it needs a rebuild.
	storedFixed = "fixed"
)

type storedParams struct {
	Schema string `json:"schema"`
	Table  string `json:"table"`
	Column string `json:"column"`
	Type   string `json:"type,omitempty"`
	Value  string `json:"value,omitempty"`
}

// ToStored maps validated rules to their rows; newID names each row.
func ToStored(rules []Rule, newID func() (string, error)) ([]store.MaskingRule, error) {
	// ref: a590e6b22fff
	out := make([]store.MaskingRule, 0, len(rules))
	for _, r := range rules {
		id, err := newID()
		if err != nil {
			return nil, err
		}
		p := storedParams{Schema: r.Schema, Table: r.Table, Column: r.Column, Value: r.Value}
		kind := r.Transform
		switch r.Transform {
		case FakeEmail:
			kind, p.Type = storedFake, storedFakeEmail
		case FakeName:
			kind, p.Type = storedFake, storedFakeName
		case Fixed:
			kind, p.Type = storedFake, storedFixed
		}
		body, err := json.Marshal(p)
		if err != nil {
			return nil, fmt.Errorf("dbmask: encode rule: %w", err)
		}
		out = append(out, store.MaskingRule{ID: id, Target: r.Target(), Kind: kind, Params: string(body)})
	}
	return out, nil
}

// FromStored reads rows back and refuses any row it does not fully understand.
func FromStored(rows []store.MaskingRule) ([]Rule, error) {
	out := make([]Rule, 0, len(rows))
	for _, row := range rows {
		var p storedParams
		if err := json.Unmarshal([]byte(row.Params), &p); err != nil {
			return nil, fmt.Errorf("%w: stored rule %q", ErrInvalidRule, row.Target)
		}
		kind := row.Kind
		if kind == storedFake {
			switch p.Type {
			case storedFakeEmail:
				kind = FakeEmail
			case storedFakeName:
				kind = FakeName
			case storedFixed:
				kind = Fixed
			}
		}
		out = append(out, Rule{Schema: p.Schema, Table: p.Table, Column: p.Column, Transform: kind, Value: p.Value})
	}
	return Validate(out)
}
