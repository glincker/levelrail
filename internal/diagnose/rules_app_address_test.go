package diagnose

import "testing"

func TestRuleAppAddress(t *testing.T) {
	fact := []AddressFact{{Key: "API_URL", Host: "api", Port: 3000}}
	for _, tc := range []struct {
		name, log string
		facts     []AddressFact
		want      bool
	}{
		{name: "refused", log: "Error: connect ECONNREFUSED api:3000", facts: fact, want: true},
		{name: "host not found", log: "getaddrinfo ENOTFOUND api", facts: fact, want: true},
		{name: "another port", log: "connect ECONNREFUSED api:9999", facts: fact},
		{name: "nothing known", log: "connect ECONNREFUSED api:3000"},
		{name: "database stays with its rule", log: "connect ECONNREFUSED db:5432", facts: []AddressFact{{Key: "API_URL", Host: "db", Port: 5432}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := false
			for _, c := range ApplyAppAddress(Result{}, Input{ServiceName: "web", RecentLogLines: []string{tc.log}, Facts: Facts{Addresses: tc.facts}}).Causes {
				got = got || c.Code == CauseAppAddress
			}
			if got != tc.want {
				t.Fatalf("cause reported = %v, want %v", got, tc.want)
			}
		})
	}
}
