//go:build !addons_dev

package addons

// Release, CLI, agent and MCP builds never accept an unpinned root; no setting flips this.
const devKeysAllowed = false
