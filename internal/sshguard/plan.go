package sshguard

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// A table of our own: a drop here is final whatever ufw or firewalld allow, and
// deleting the table removes exactly what Levelrail added.
const tableName = "levelrail_sshguard"

func setName(a netip.Addr) string {
	// ref: 6556446a340f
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
		{"add", "set", "inet", tableName, "unblocked4", "{ type ipv4_addr ; flags timeout ; }"},
		{"add", "set", "inet", tableName, "unblocked6", "{ type ipv6_addr ; flags timeout ; }"},
		{"add", "chain", "inet", tableName, "input", "{ type filter hook input priority -10 ; policy accept ; }"},
		{"flush", "chain", "inet", tableName, "input"},
		rule("ip", "block4"),
		rule("ip6", "block6"),
	}
}

func ensureTable(ctx context.Context, d Deps) error {
	out, err := d.Run(ctx, "nft", "list", "chain", "inet", tableName, "input")
	if err == nil && strings.Contains(string(out), "@block4") && strings.Contains(string(out), "@block6") {
		// A table from before the unblocked sets still needs them.
		if _, err := d.Run(ctx, "nft", "list", "set", "inet", tableName, "unblocked4"); err == nil {
			return nil
		}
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

// unblock releases one address and keeps it from being blocked again for one window.
func unblock(ctx context.Context, d Deps, res *Response, a netip.Addr, seconds int64) error {
	if err := remember(ctx, d, a, seconds); err != nil {
		return err
	}
	return remove(ctx, d, res, a)
}

func remember(ctx context.Context, d Deps, a netip.Addr, seconds int64) error {
	if seconds <= 0 {
		return nil
	}
	set := strings.Replace(setName(a), "block", "unblocked", 1)
	el := "{ " + a.String() + " timeout " + strconv.FormatInt(seconds, 10) + "s }"
	return nft(ctx, d, "add", "element", "inet", tableName, set, el)
}

// flush releases every block and leaves the guard on.
func flush(ctx context.Context, d Deps, res *Response, seconds int64) error {
	for _, b := range res.Blocks {
		a, err := netip.ParseAddr(b.IP)
		if err != nil {
			continue
		}
		if err := remember(ctx, d, a, seconds); err != nil {
			return err
		}
	}
	for _, set := range []string{"block4", "block6"} {
		if err := nft(ctx, d, "flush", "set", "inet", tableName, set); err != nil {
			return err
		}
	}
	res.Blocks = []Block{}
	return nil
}

func nft(ctx context.Context, d Deps, args ...string) error {
	if out, err := d.Run(ctx, "nft", args...); err != nil {
		return fmt.Errorf("sshguard: nft %s: %s: %w", args[0], strings.TrimSpace(string(out)), err)
	}
	return nil
}
