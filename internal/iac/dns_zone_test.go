package iac

import "testing"

const zoneDoc = "version: 1\nkind: DNSZone\nmetadata: {name: example.com}\nspec:\n  records:\n    - {name: www, type: A, values: [203.0.113.2]}\n"

func TestDNSZoneUpdatesDeclaredRecordsOnly(t *testing.T) {
	f := newFake()
	f.route("GET", `/api/v1/dns/zones`, func(_ []string, _ map[string]any) (any, error) {
		return map[string]any{"zones": []map[string]any{{"id": "z1", "name": "example.com", "provider": "cloudflare"}}}, nil
	})
	f.route("GET", `/api/v1/dns/zones/z1/records\?provider=cloudflare`, func(_ []string, _ map[string]any) (any, error) {
		return map[string]any{"records": []map[string]any{
			{"name": "www", "type": "A", "ttl": 300, "values": []string{"203.0.113.1"}},
			{"name": "other", "type": "A", "ttl": 300, "values": []string{"203.0.113.9"}},
		}}, nil
	})
	f.route("PUT", `/api/v1/dns/zones/z1/records\?provider=cloudflare`, func(_ []string, _ map[string]any) (any, error) {
		return nil, nil
	})
	out := applyAll(t, f, zoneDoc, Options{})
	if out.Applied != 1 || f.writeCount() != 1 {
		t.Fatalf("applied %d, writes %v", out.Applied, f.writes)
	}
}
