package exposure

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func TestPlanIncludesIp6tables(t *testing.T) {
	p, err := newTestManager(&fakeChain{}).Plan(Restriction{Port: 8108, Allow: []string{"10.0.0.2"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.IPv6Commands) != 1 || !strings.HasPrefix(p.IPv6Commands[0], "ip6tables ") ||
		!strings.HasSuffix(p.IPv6Commands[0], "--comment acme:exposure:tcp/8108 -j DROP") {
		t.Fatalf("ipv6 commands = %v", p.IPv6Commands)
	}
}

// TestApplyMirrorsToIp6tables walks apply, change and remove on each kind of
// IPv6 host, and checks a missing or disabled IPv6 path never fails the v4 path.
func TestApplyMirrorsToIp6tables(t *testing.T) {
	failing := func(out string) Runner {
		return func(context.Context, string, ...string) ([]byte, error) {
			return []byte(out), errors.New("exit status 1")
		}
	}
	tests := []struct {
		name     string
		run6     func(*fakeChain) Runner
		noBinary bool
		mirrored bool
	}{
		{"dual stack", func(f *fakeChain) Runner { return f.run }, false, true},
		{"no ip6tables binary", func(f *fakeChain) Runner { return f.run }, true, false},
		{"ipv6 off in kernel", func(*fakeChain) Runner {
			return failing("ip6tables v1.8.7 (legacy): can't initialize ip6tables table `filter': Address family not supported by protocol")
		}, false, false},
		{"no ipv6 docker chain", func(*fakeChain) Runner { return failing("ip6tables: No chain/target/match by that name.") }, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v4, v6 := &fakeChain{rules: []string{"-j RETURN"}}, &fakeChain{rules: []string{"-j RETURN"}}
			m := newTestManager(v4)
			m.SetIPv6Runner(tc.run6(v6))
			m.lookPath = func(bin string) (string, error) {
				if tc.noBinary && bin == binV6 {
					return "", exec.ErrNotFound
				}
				return "/sbin/" + bin, nil
			}
			ctx := context.Background()
			for _, allow := range [][]string{{"10.0.0.2"}, {"10.0.0.3", "10.0.0.4"}} {
				if _, err := m.Apply(ctx, Restriction{Port: 8108, Allow: allow}); err != nil {
					t.Fatalf("apply %v: %v", allow, err)
				}
				if len(v4.rules) != len(allow)+2 {
					t.Fatalf("v4 rules = %v", v4.rules)
				}
				want := 1
				if tc.mirrored {
					want = 2
				}
				if len(v6.rules) != want || (tc.mirrored && !strings.HasSuffix(v6.rules[0], "acme:exposure:tcp/8108 -j DROP")) {
					t.Fatalf("v6 rules = %v", v6.rules)
				}
			}
			if err := m.Remove(ctx, 8108, "tcp"); err != nil {
				t.Fatal(err)
			}
			if len(v4.rules) != 1 || len(v6.rules) != 1 {
				t.Fatalf("after remove v4=%v v6=%v", v4.rules, v6.rules)
			}
		})
	}
}

func TestAuditReportsIPv4OnlyOnDualStack(t *testing.T) {
	v4 := chainOf("-A DOCKER-USER -p tcp -m conntrack --ctorigdstport 8108 --ctdir ORIGINAL -s 10.0.0.2/32 -m comment --comment acme:exposure:tcp/8108 -j RETURN",
		"-A DOCKER-USER -p tcp -m conntrack --ctorigdstport 8108 --ctdir ORIGINAL -m comment --comment acme:exposure:tcp/8108 -j DROP")
	v6Drop := chainOf("-A DOCKER-USER -p tcp -m conntrack --ctorigdstport 8108 --ctdir ORIGINAL -m comment --comment acme:exposure:tcp/8108 -j DROP")
	tests := []struct {
		name     string
		binds    []string
		v6       *Chain
		ipv4Only bool
	}{
		{"v4 bind only", []string{"0.0.0.0"}, nil, false},
		{"dual stack mirrored", []string{"0.0.0.0", "::"}, &v6Drop, false},
		{"dual stack no ip6tables", []string{"0.0.0.0", "::"}, &Chain{Reason: "ip6tables is not installed here"}, true},
		{"dual stack empty v6 chain", []string{"0.0.0.0", "::"}, &Chain{Readable: true}, true},
		{"dual stack v6 not read", []string{"0.0.0.0", "::"}, nil, true},
		{"ipv6 off", []string{"0.0.0.0", "::"}, &Chain{IPv6Off: true}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			chain := v4
			chain.IPv6 = tc.v6
			var ports []PortBinding
			for _, b := range tc.binds {
				ports = append(ports, PortBinding{HostIP: b, HostPort: 8108, ContainerPort: 8108, Protocol: "tcp"})
			}
			got := Audit([]Container{{ID: "a", Name: "ts", Image: "typesense/typesense", Running: true, Ports: ports}}, chain, testPrefix)
			if len(got) != 1 || got[0].Class != ClassRestricted || got[0].IPv4Only != tc.ipv4Only || got[0].NeedsAttention() != tc.ipv4Only {
				t.Fatalf("finding = %+v", got)
			}
			if tc.ipv4Only != strings.Contains(got[0].Explanation, "IPv4 only") {
				t.Fatalf("explanation = %q", got[0].Explanation)
			}
		})
	}
}
