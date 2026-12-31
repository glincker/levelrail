// Package mcpmeta holds the MCP tool labels as data, so the server can
// judge a tool call without linking the tool code or the MCP SDK.
package mcpmeta

// Class is a tool's blast radius, the single source for its MCP
// annotations, the server modes, and the assistant's confirmation gate.
type Class int

const (
	// ClassUnset is the zero value of an unclassified tool.
	ClassUnset Class = iota
	// ClassRead tools change nothing.
	ClassRead
	// ClassMutate tools change state but can be undone or re-run.
	ClassMutate
	// ClassDestructive tools delete, roll back or tear down state.
	ClassDestructive
)

func (c Class) String() string {
	switch c {
	case ClassRead:
		return "read"
	case ClassMutate:
		return "mutate"
	case ClassDestructive:
		return "destructive"
	default:
		return "unclassified"
	}
}

// Flag is a set of risk markers on a tool.
type Flag uint8

const (
	// FlagSensitive marks a tool that touches credentials, secrets or
	// command output.
	FlagSensitive Flag = 1 << iota
	// FlagOutbound marks a tool that reaches outside the control plane
	// (the MCP open-world hint).
	FlagOutbound
	// FlagUntrusted marks a tool whose result carries workload or
	// third-party authored text.
	FlagUntrusted
	// FlagWriteGate marks a write tool that exists only when the server
	// runs with Options.AllowWrite.
	FlagWriteGate
)

// Meta is one tool's classification.
type Meta struct {
	Class Class
	Group string
	Flags Flag
}

// Sensitive reports whether the tool touches credentials, secrets or command output.
func (m Meta) Sensitive() bool { return m.Flags&FlagSensitive != 0 }

// Outbound reports whether the tool reaches outside the control plane.
func (m Meta) Outbound() bool { return m.Flags&FlagOutbound != 0 }

// Untrusted reports whether the tool's result carries attacker-influenced text.
func (m Meta) Untrusted() bool { return m.Flags&FlagUntrusted != 0 }

// WriteGated reports whether the tool is hidden unless the server runs with AllowWrite.
func (m Meta) WriteGated() bool { return m.Flags&FlagWriteGate != 0 }

const (
	// MetaSensitiveKey is the tool _meta key set on sensitive tools.
	MetaSensitiveKey = "levelrail/sensitive"
	// MetaUntrustedKey is the tool _meta key set on tools whose result carries untrusted text.
	MetaUntrustedKey = "levelrail/untrusted-output"
)

// PluginsGroup is the toolset of the plugin tools.
const PluginsGroup = "plugins"

const (
	clsR = ClassRead
	clsM = ClassMutate
	clsD = ClassDestructive

	sens = FlagSensitive
	outb = FlagOutbound
	unt  = FlagUntrusted
	wg   = FlagWriteGate
)

// Lookup returns a tool's classification.
func Lookup(name string) (Meta, bool) {
	m, ok := Tools[name]
	return m, ok
}
