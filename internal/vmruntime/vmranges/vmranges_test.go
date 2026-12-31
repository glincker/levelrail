package vmranges

import (
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime/guest"
)

func TestCheck(t *testing.T) {
	const head = "Routing tables\n\nInternet:\nDestination Gateway Flags Netif Expire\ndefault 10.0.0.1 UGScg en0\n127 127.0.0.1 UCS lo0\n"
	for _, tc := range []struct {
		name, rows string
		want       []string
	}{
		{"none", "", nil},
		{"home network on the gateway", "192.168.5 link#4 UCS en0\n", []string{"gateway"}},
		{"vpn over everything private", "172.16/12 10.8.0.1 UGSc utun3\n", []string{"container"}},
		{"split vpn host route", "172.29.1.1/32 10.8.0.1 UGHS utun3\n", []string{"container"}},
		{"unrelated vpn", "10/8 10.8.0.1 UGSc utun3\n", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Check(ParseRoutes(head+tc.rows), guest.DefaultOptions())
			if len(got) != len(tc.want) {
				t.Fatalf("got %+v", got)
			}
			for i, c := range got {
				if c.Range != tc.want[i] {
					t.Errorf("range = %s, want %s", c.Range, tc.want[i])
				}
			}
		})
	}
}
