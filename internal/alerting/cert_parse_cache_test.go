package alerting

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type countingCertSource struct {
	*fakeCertSource
	gets int
}

func (c *countingCertSource) GetCertStorageValue(ctx context.Context, key string) (*store.CertStorageValue, error) {
	c.gets++
	return c.fakeCertSource.GetCertStorageValue(ctx, key)
}

func TestLeafCacheReusesParsedCertAndStaysBounded(t *testing.T) {
	now := time.Now()
	one := genCertPEM(t, "one.example.com", now, now.Add(time.Hour))
	two := genCertPEM(t, "two.example.com", now, now.Add(time.Hour))
	c := &leafCache{max: 1}

	first, err := c.parse(one)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if again, _ := c.parse(one); again != first {
		t.Error("same bytes were parsed twice")
	}
	other, err := c.parse(two)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if other.Subject.CommonName != "two.example.com" || len(c.entries) != 1 {
		t.Errorf("got %q with %d entries, want two.example.com and 1", other.Subject.CommonName, len(c.entries))
	}
	for raw, want := range map[string]int{"": defaultCertParseCacheMax, "0": 0, "7": 7, "-1": defaultCertParseCacheMax} {
		if got := certParseCacheMax(raw); got != want {
			t.Errorf("certParseCacheMax(%q) = %d, want %d", raw, got, want)
		}
	}
}

func TestListCertificatesReadsMarkerOnlyWhenStored(t *testing.T) {
	now := time.Now()
	src := &countingCertSource{fakeCertSource: newFakeCertSource()}
	src.seed(t, "plain.example.com", now.Add(-time.Hour), now.Add(48*time.Hour))
	src.seed(t, "marked.example.com", now.Add(-time.Hour), now.Add(48*time.Hour))
	issued := now.Add(-time.Minute).UTC()
	src.certs[store.CertIssuedMarkerKey("certificates/internal/marked.example.com/marked.example.com.crt")] = []byte(issued.Format(time.RFC3339Nano))

	infos, err := ListCertificates(context.Background(), src, 0, now, nil)
	if err != nil {
		t.Fatalf("ListCertificates: %v", err)
	}
	if src.gets != 3 {
		t.Errorf("reads = %d, want 3: two certificates and one marker", src.gets)
	}
	if len(infos) != 2 || !infos[0].StoredAt.Equal(issued) || !infos[1].StoredAt.IsZero() {
		t.Errorf("infos = %+v, want the marker time on marked.example.com only", infos)
	}
}
