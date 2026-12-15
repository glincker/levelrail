package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/awshub"
)

type fakeAWSHub struct{ items []awshub.Item }

func (fakeAWSHub) Status(context.Context) (awshub.Status, error) { return awshub.Status{}, nil }
func (fakeAWSHub) ConnectWith(context.Context, awshub.Input, bool) (awshub.Status, error) {
	return awshub.Status{}, nil
}
func (fakeAWSHub) Recheck(context.Context) (awshub.Status, error) { return awshub.Status{}, nil }
func (fakeAWSHub) Disconnect(context.Context) error               { return nil }
func (f fakeAWSHub) Inventory(_ context.Context, kind string) ([]awshub.Item, error) {
	if kind == awshub.KindInstances {
		return f.items, nil
	}
	return nil, nil
}

func TestAWSHubInventoryShape(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.awsHub = fakeAWSHub{items: []awshub.Item{{Provider: "aws", Kind: "instances", ID: "i-1", Name: "web", Status: "running"}, {ID: "i-2"}}}

	rec := doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/aws/inventory?kind=instances&limit=1", "")
	var page struct {
		Kind  string `json:"kind"`
		Total int    `json:"total"`
		Limit int    `json:"limit"`
		Items []struct {
			ID, Name, Status string
		} `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &page) != nil || page.Kind != "instances" || page.Total != 2 || page.Limit != 1 || len(page.Items) != 1 || page.Items[0].Name != "web" {
		t.Fatalf("inventory %d: %s", rec.Code, rec.Body)
	}
	rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/aws/inventory?kind=vpcs", "")
	if !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Fatalf("empty list must be []: %s", rec.Body)
	}
	if rec = doPolicy(t, rt, cookie, http.MethodGet, "/api/v1/aws/inventory?kind=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad kind %d", rec.Code)
	}
}
