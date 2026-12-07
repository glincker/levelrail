package store

import "testing"

func TestServiceResourcesReserved(t *testing.T) {
	var nilRes *ServiceResources
	if m, c := nilRes.Reserved(); m != 0 || c != 0 {
		t.Fatalf("nil = %d, %d", m, c)
	}
	limits := &ServiceResources{MemoryBytes: 512 << 20, NanoCPUs: 1_000_000_000}
	if m, c := limits.Reserved(); m != 512<<20 || c != 1_000_000_000 {
		t.Fatalf("no requests must reserve the limits, got %d, %d", m, c)
	}
	limits.RequestMemoryBytes = 128 << 20
	if m, c := limits.Reserved(); m != 128<<20 || c != 1_000_000_000 {
		t.Fatalf("memory request only: got %d, %d", m, c)
	}
	limits.RequestNanoCPUs = 250_000_000
	if m, c := limits.Reserved(); m != 128<<20 || c != 250_000_000 {
		t.Fatalf("both requests: got %d, %d", m, c)
	}
}

func TestServiceResourcesQuotaCharge(t *testing.T) {
	r := &ServiceResources{MemoryBytes: 64 << 30, RequestMemoryBytes: 1 << 20, NanoCPUs: 1e9, RequestNanoCPUs: 1e8}
	if m, c := r.QuotaCharge(); m != 64<<30 || c != 1e9 {
		t.Fatalf("quota must charge the limit, got %d, %d", m, c)
	}
	r = &ServiceResources{RequestMemoryBytes: 1 << 20}
	if m, _ := r.QuotaCharge(); m != 1<<20 {
		t.Fatalf("no limit charges the request, got %d", m)
	}
}
