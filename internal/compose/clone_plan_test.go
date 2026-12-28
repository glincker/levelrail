package compose

import (
	"strings"
	"testing"
)

const cloneFixture = `services:
  web:
    image: nginx
    volumes:
      - data:/data
x-levelrail-domains:
  web: shop.example.com
volumes:
  data:
`

func TestPlanCloneRenamesVolumesAndDomains(t *testing.T) {
	drop := func(string) string { return "" }
	plan, err := PlanClone([]byte(cloneFixture), "shop", "stage", nil, drop)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Volumes) != 1 || plan.Volumes[0].From != "app-shop-web-data" || plan.Volumes[0].To != "app-stage-web-data" {
		t.Fatalf("volumes = %+v", plan.Volumes)
	}
	if len(plan.Domains) != 1 || plan.Domains[0].To != "" {
		t.Fatalf("domains = %+v", plan.Domains)
	}
	out, err := RewriteDomains([]byte(cloneFixture), drop)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "shop.example.com") {
		t.Fatalf("source domain survived: %s", out)
	}
}
