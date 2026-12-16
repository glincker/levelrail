package sshguard

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseSSHDLines(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	cases := []struct {
		name, line, ip string
	}{
		{"password", "1799999999.1 h sshd[1]: Failed password for root from 198.51.100.1 port 4 ssh2", "198.51.100.1"},
		{"invalid user password", "1799999999.1 h sshd[1]: Failed password for invalid user a b from 198.51.100.2 port 4 ssh2", "198.51.100.2"},
		{"injected name", "1799999999.1 h sshd[1]: Failed password for invalid user x from 8.8.8.8 port 1 from 198.51.100.3 port 4 ssh2", "198.51.100.3"},
		{"invalid user", "2027-01-15T07:59:00.5+00:00 h sshd[2]: Invalid user admin from 198.51.100.4 port 9", "198.51.100.4"},
		{"preauth closed", "1799999999.1 h sshd-session[3]: Connection closed by authenticating user root 198.51.100.5 port 9 [preauth]", "198.51.100.5"},
		{"preauth too many", "1799999999.1 h sshd[3]: Disconnecting invalid user q 198.51.100.6 port 9: Too many authentication failures [preauth]", "198.51.100.6"},
		{"ipv6 publickey", "1799999999.1 h sshd[4]: Failed publickey for git from 2001:db8::9 port 4 ssh2: RSA SHA256:abc", "2001:db8::9"},
		{"syslog date", "Jan 15 07:00:00 h sshd[5]: Failed password for root from 198.51.100.7 port 4 ssh2", "198.51.100.7"},
		{"not sshd", "1799999999.1 h sudo[1]: Failed password for root from 198.51.100.8 port 4 ssh2", ""},
		{"garbage", "1799999999.1 h sshd[1]: Failed password for root from nowhere port 4 ssh2", ""},
	}
	for _, c := range cases {
		ev := Parse(c.line, now)
		if c.ip == "" {
			if len(ev.Failures) != 0 {
				t.Errorf("%s: parsed %v", c.name, ev.Failures)
			}
			continue
		}
		if len(ev.Failures[netip.MustParseAddr(c.ip)]) != 1 || len(ev.Failures) != 1 {
			t.Errorf("%s: got %v", c.name, ev.Failures)
		}
	}
}

func TestApplyPlanSSHGuard(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	var log strings.Builder
	for i := 0; i < 5; i++ {
		log.WriteString("1799999990.0 h sshd[1]: Failed password for root from 198.51.100.1 port 4 ssh2\n")
		log.WriteString("1799999990.0 h sshd[2]: Failed password for root from 198.51.100.2 port 4 ssh2\n")
	}
	log.WriteString("1799999995.0 h sshd[9]: Accepted publickey for root from 198.51.100.2 port 4 ssh2: ED25519 SHA256:x\n")
	var calls []string
	d := Deps{
		GOOS: "linux", Now: func() time.Time { return now },
		LookPath: func(n string) (string, error) { return n, nil },
		ReadFile: func(string) ([]byte, error) { return []byte("Port 2222\n"), nil },
		Glob:     func(string) ([]string, error) { return nil, nil },
		Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
			if name == "journalctl" {
				return []byte(log.String()), nil
			}
			if args[0] == "-j" || args[0] == "list" {
				return []byte("Error: No such file or directory"), errors.New("exit 1")
			}
			calls = append(calls, strings.Join(args, " "))
			return nil, nil
		},
	}
	res, err := Handle(context.Background(), d, Request{Op: OpTick, MaxFailures: 5, WindowSeconds: 600, BlockSeconds: 3600, MaxBlocks: 8})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"add table inet levelrail_sshguard",
		"add set inet levelrail_sshguard block4 { type ipv4_addr ; flags timeout ; }",
		"add set inet levelrail_sshguard block6 { type ipv6_addr ; flags timeout ; }",
		"add chain inet levelrail_sshguard input { type filter hook input priority -10 ; policy accept ; }",
		"flush chain inet levelrail_sshguard input",
		"add rule inet levelrail_sshguard input tcp dport { 2222 } ip saddr @block4 drop",
		"add rule inet levelrail_sshguard input tcp dport { 2222 } ip6 saddr @block6 drop",
		"add element inet levelrail_sshguard block4 { 198.51.100.1 timeout 3600s }",
	}
	if !slices.Equal(calls, want) || !slices.Equal(res.Blocked, []string{"198.51.100.1"}) {
		t.Fatalf("calls:\n%s\nblocked %v", strings.Join(calls, "\n"), res.Blocked)
	}
}
