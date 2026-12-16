package sshguard

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// A table of our own: a drop here is final whatever ufw or firewalld allow, and
// deleting the table removes exactly what Levelrail added.
const tableName = "levelrail_sshguard"

func setName(a netip.Addr) string {
	if a.Is4() {
		return "block4"
	}
	return "block6"
}

// setupPlan is the nft calls that create the table, only for the SSH ports.
func setupPlan(ports []string) [][]string {
	match := []string{"tcp", "dport", "{ " + strings.Join(ports, ", ") + " }"}
	rule := func(family, set string) []string {
		return slices.Concat([]string{"add", "rule", "inet", tableName, "input"}, match, []string{family, "saddr", "@" + set, "drop"})
	}
	return [][]string{
		{"add", "table", "inet", tableName},
		{"add", "set", "inet", tableName, "block4", "{ type ipv4_addr ; flags timeout ; }"},
		{"add", "set", "inet", tableName, "block6", "{ type ipv6_addr ; flags timeout ; }"},
		{"add", "chain", "inet", tableName, "input", "{ type filter hook input priority -10 ; policy accept ; }"},
		{"flush", "chain", "inet", tableName, "input"},
		rule("ip", "block4"),
		rule("ip6", "block6"),
	}
}

func ensureTable(ctx context.Context, d Deps) error {
	out, err := d.Run(ctx, "nft", "list", "chain", "inet", tableName, "input")
	if err == nil && strings.Contains(string(out), "@block4") && strings.Contains(string(out), "@block6") {
		return nil
	}
	for _, args := range setupPlan(sshPorts(d)) {
		if err := nft(ctx, d, args...); err != nil {
			return err
		}
	}
	return nil
}

func remove(ctx context.Context, d Deps, res *Response, a netip.Addr) error {
	i := slices.IndexFunc(res.Blocks, func(b Block) bool { return b.IP == a.String() })
	if i < 0 {
		return nil
	}
	if err := nft(ctx, d, "delete", "element", "inet", tableName, setName(a), "{ "+a.String()+" }"); err != nil {
		return err
	}
	res.Blocks = slices.Delete(res.Blocks, i, i+1)
	return nil
}

func nft(ctx context.Context, d Deps, args ...string) error {
	if out, err := d.Run(ctx, "nft", args...); err != nil {
		return fmt.Errorf("sshguard: nft %s: %s: %w", args[0], strings.TrimSpace(string(out)), err)
	}
	return nil
}
