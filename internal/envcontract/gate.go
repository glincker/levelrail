package envcontract

import (
	"context"
	"fmt"
)

// Gate modes, the values of the env.contract.mode setting.
const (
	ModeOff   = "off"
	ModeWarn  = "warn"
	ModeBlock = "block"
)

// BlockedPrefix starts the message of a blocked deploy. The failure classifier
// keys on the matching phrase, so change both together.
const BlockedPrefix = "env contract not met, deploy stopped before any container changed: "

// BlockedError stops a deploy. It carries key names and reasons, never values.
type BlockedError struct{ Violations []Violation }

func (e *BlockedError) Error() string {
	return BlockedPrefix + Summary(e.Violations)
}

// LookupError stops a block-mode deploy when the contract could not be read.
// It carries no cause text so a store error never reaches a deploy message.
type LookupError struct{}

func (*LookupError) Error() string {
	return "env contract could not be checked, deploy stopped before any container changed: try again"
}

// Gate runs the contract check for a deploy. Every dependency is a func so
// the gate stays free of the store and the settings service.
type Gate struct {
	Rules  func(ctx context.Context, app string) ([]Rule, error)
	Base   func(ctx context.Context, app string) (Env, error)
	Mode   func(ctx context.Context) string
	Record func(ctx context.Context, app, attemptID string, v []Violation)
}

// Check merges overlay over the app's stored env and evaluates the contract.
// Only the block mode returns an error. A lookup failure fails closed in block
// mode and never blocks in warn mode.
func (g Gate) Check(ctx context.Context, app, attemptID string, overlay Env) error {
	mode := g.Mode(ctx)
	if mode == ModeOff {
		return nil
	}
	lookupFailed := func() error {
		if mode == ModeBlock {
			return &LookupError{}
		}
		return nil
	}
	rules, err := g.Rules(ctx, app)
	if err != nil {
		return lookupFailed()
	}
	if len(rules) == 0 {
		return nil
	}
	base, err := g.Base(ctx, app)
	if err != nil {
		return lookupFailed()
	}
	env := Env{}
	for k, e := range base {
		env[k] = e
	}
	for k, e := range overlay {
		env[k] = e
	}
	v := Evaluate(rules, env)
	if len(v) == 0 {
		return nil
	}
	if g.Record != nil {
		g.Record(ctx, app, attemptID, v)
	}
	if mode == ModeBlock {
		return &BlockedError{Violations: v}
	}
	return nil
}

// Describe is the one line shown for violations in a warn event.
func Describe(v []Violation) string {
	return fmt.Sprintf("%d env contract violation(s): %s", len(v), Summary(v))
}

// FromParts builds an Env from plain values and names whose value is resolved elsewhere.
func FromParts(plain map[string]string, secretNames, otherOpaque []string) Env {
	env := Env{}
	for k, v := range plain {
		env[k] = PlainEntry(v)
	}
	for _, k := range otherOpaque {
		env[k] = OpaqueEntry(false)
	}
	for _, k := range secretNames {
		env[k] = OpaqueEntry(true)
	}
	return env
}
