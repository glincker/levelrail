package cloudspend

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func fixedCfg() func() Config {
	return func() Config {
		return Config{MaxPages: 3, Now: func() time.Time { return time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC) }}
	}
}

func TestDigitalOceanBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.Path != "/customers/my/balance" {
			http.Error(w, "bad", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"month_to_date_usage":"10.00","generated_at":"2026-11-10T20:00:00Z"}`))
	}))
	defer srv.Close()
	r := NewDigitalOceanReader("tok", srv.URL, fixedCfg())
	rep, err := r.Spend(context.Background(), SpendQuery{AccountID: "a"})
	if err != nil || rep.Totals[0] != (Total{Currency: "USD", Amount: 10}) || rep.Source != SourceBalance || rep.Estimated {
		t.Fatalf("rep %+v err %v", rep, err)
	}
	fc, err := r.Forecast(context.Background(), SpendQuery{AccountID: "a"})
	if err != nil || fc.Source != ForecastLinear || fc.Amount < 29 || fc.Amount > 31 {
		t.Fatalf("fc %+v err %v", fc, err)
	}
}

func TestHetznerEstimate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/server_types":
			_, _ = w.Write([]byte(`{"server_types":[{"name":"cx22","prices":[{"location":"fsn1","price_hourly":{"gross":"0.01"},"price_monthly":{"gross":"2.00"}}]}],"meta":{"pagination":{"next_page":null}}}`))
		case "/servers":
			_, _ = w.Write([]byte(`{"servers":[
			 {"id":7,"name":"old","created":"2026-10-01T00:00:00Z","server_type":{"name":"cx22"},"location":{"name":"fsn1"}},
			 {"id":8,"name":"new","created":"2026-11-10T00:00:00Z","server_type":{"name":"cx22"},"datacenter":{"location":{"name":"fsn1"}}},
			 {"id":9,"name":"unpriced","created":"2026-10-01T00:00:00Z","server_type":{"name":"zz"},"location":{"name":"fsn1"}}],
			 "meta":{"pagination":{"next_page":null}}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	rep, err := NewHetznerReader("tok", srv.URL, fixedCfg()).Spend(context.Background(), SpendQuery{AccountID: "a", ByResource: true})
	if err != nil || !rep.Estimated || rep.Source != SourceEstimate {
		t.Fatalf("rep %+v err %v", rep, err)
	}
	// old is capped at 2.00, new ran 24h at 0.01.
	if got := rep.Totals[0]; got.Currency != "EUR" || got.Amount < 2.23 || got.Amount > 2.25 || len(rep.ByResource) != 2 {
		t.Fatalf("totals %+v resources %+v", rep.Totals, rep.ByResource)
	}
}

func TestRegistry(t *testing.T) {
	if _, err := New("nope", nil, fixedCfg()); err == nil {
		t.Fatal("unknown provider must fail")
	}
	if got := Providers(); len(got) != 3 {
		t.Fatalf("providers %v", got)
	}
	if _, err := New(ProviderHetzner, Credentials{"token": "t"}, fixedCfg()); err != nil {
		t.Fatal(err)
	}
}
