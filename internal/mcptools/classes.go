package mcptools

import (
	"context"
	"sort"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/mcpmeta"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The labels live in mcpmeta so the server can read them without this package.
type (
	// Class is a tool's blast radius.
	Class = mcpmeta.Class
	// Meta is one tool's classification.
	Meta = mcpmeta.Meta
)

// The classes of mcpmeta.
const (
	ClassUnset       = mcpmeta.ClassUnset
	ClassRead        = mcpmeta.ClassRead
	ClassMutate      = mcpmeta.ClassMutate
	ClassDestructive = mcpmeta.ClassDestructive
)

const (
	clsR = ClassRead
	clsM = ClassMutate
	clsD = ClassDestructive

	sens = mcpmeta.FlagSensitive
	outb = mcpmeta.FlagOutbound

	// MetaSensitiveKey is the tool _meta key set on sensitive tools.
	MetaSensitiveKey = mcpmeta.MetaSensitiveKey
	// MetaUntrustedKey is the tool _meta key set on tools whose result carries untrusted text.
	MetaUntrustedKey = mcpmeta.MetaUntrustedKey
)

var toolTable = mcpmeta.Tools

// Lookup returns a tool's classification.
func Lookup(name string) (Meta, bool) {
	return mcpmeta.Lookup(name)
}

// Groups returns every toolset name, sorted.
func Groups() []string {
	seen := map[string]struct{}{}
	for _, m := range toolTable {
		seen[m.Group] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for g := range seen {
		names = append(names, g)
	}
	sort.Strings(names)
	return names
}

// annotationsFor treats an unclassified name as destructive and sensitive
// so it fails safe until TestEveryToolClassified forces a table entry.
func annotationsFor(name string) (*mcp.ToolAnnotations, map[string]any) {
	m, ok := toolTable[name]
	if !ok {
		m = Meta{Class: ClassDestructive, Flags: sens | outb}
	}
	open := m.Outbound()
	a := &mcp.ToolAnnotations{
		ReadOnlyHint:  m.Class == ClassRead,
		OpenWorldHint: &open,
	}
	if m.Class != ClassRead {
		destructive := m.Class == ClassDestructive
		a.DestructiveHint = &destructive
		a.IdempotentHint = strings.HasPrefix(name, "set_")
	}
	meta := map[string]any{}
	if m.Sensitive() {
		meta[MetaSensitiveKey] = true
	}
	if m.Untrusted() {
		meta[MetaUntrustedKey] = true
	}
	if len(meta) == 0 {
		meta = nil
	}
	return a, meta
}

// addTool registers a tool with annotations derived from toolTable.
func addTool[In, Out any](s *mcp.Server, t *mcp.Tool, h mcp.ToolHandlerFor[In, Out]) {
	t.Annotations, t.Meta = annotationsFor(t.Name)
	if m, ok := toolTable[t.Name]; ok && m.Untrusted() {
		h = wrapUntrustedResult(t.Name, h)
	}
	if t.OutputSchema == nil {
		if slim := slimOutputSchema[Out](t.Name); slim != nil {
			t.OutputSchema = slim
		}
	}
	mcp.AddTool(s, t, withAgentClient(withForbiddenHint(t.Name, h)))
}

// withAgentClient reports the calling MCP client's name and version on every
// API request the tool makes, so audit entries can record it.
func withAgentClient[In, Out any](h mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if req != nil && req.Session != nil {
			if p := req.Session.InitializeParams(); p != nil && p.ClientInfo != nil {
				ctx = apiclient.WithAgentClient(ctx, p.ClientInfo.Name, p.ClientInfo.Version)
			}
		}
		return h(withProgress(ctx, req), req, in)
	}
}
