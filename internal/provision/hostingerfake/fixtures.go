// Package hostingerfake is an in-memory stand-in for the Hostinger VPS API.
package hostingerfake

// VM is one fake virtual machine.
type VM struct {
	ID           int64
	Hostname     string
	State        string
	Plan         string
	DataCenterID int64
	CPUs         int
	MemoryMB     int
	DiskMB       int
	IPv4         []string
	IPv6         []string
	Template     string
	FirewallID   int64
	Locked       bool
	Keys         []string
}

// Rule is one fake firewall rule.
type Rule struct {
	ID           int64
	Protocol     string
	Port         string
	Source       string
	SourceDetail string
}

// Firewall is one fake firewall group.
type Firewall struct {
	ID     int64
	Name   string
	Synced bool
	Rules  []Rule
}

// DefaultVMs returns two machines: one running with both address families, one stopped.
func DefaultVMs() []VM {
	return []VM{
		{ID: 101, Hostname: "vps-one", State: "running", Plan: "kvm2", DataCenterID: 9, CPUs: 2, MemoryMB: 8192, DiskMB: 102400,
			IPv4: []string{"192.0.2.10"}, IPv6: []string{"2001:db8::10"}, Template: "Ubuntu 24.04", FirewallID: 7},
		{ID: 102, Hostname: "vps-two", State: "stopped", Plan: "kvm1", DataCenterID: 9, CPUs: 1, MemoryMB: 4096, DiskMB: 51200,
			IPv4: []string{"192.0.2.11"}, Template: "Debian 12"},
	}
}

// DefaultFirewalls returns one group with a rule that belongs to someone else.
func DefaultFirewalls() []Firewall {
	return []Firewall{{ID: 7, Name: "base", Rules: []Rule{{ID: 1, Protocol: "SSH", Port: "22", Source: "any", SourceDetail: "any"}}, Synced: true}}
}
