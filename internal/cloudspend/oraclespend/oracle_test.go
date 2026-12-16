package oraclespend

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cloudspend"
	"github.com/glincker/levelrail/internal/ocisign"
)

func fixedCfg() func() cloudspend.Config {
	return func() cloudspend.Config {
		return cloudspend.Config{MaxPages: 3, Now: func() time.Time { return time.Date(2026, 11, 11, 0, 0, 0, 0, time.UTC) }}
	}
}

func TestOracleRegistered(t *testing.T) {
	if len(cloudspend.Providers()) != 4 {
		t.Fatalf("providers %v", cloudspend.Providers())
	}
}

func TestOracleSpendForecastBudgets(t *testing.T) {
	var usageReqs []ociUsageRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Signature ") {
			http.Error(w, "unsigned", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, oracleUsagePath):
			var req ociUsageRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			usageReqs = append(usageReqs, req)
			if r.URL.Query().Get("page") == "" && req.Forecast == nil {
				w.Header().Set("opc-next-page", "p2")
				_, _ = w.Write([]byte(`{"items":[{"service":"Compute","computedAmount":4,"currency":"USD","extra":true}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"items":[{"service":"Block Storage","computedAmount":1,"currency":"USD"},{"service":"x","currency":"USD"}]}`))
		case strings.HasPrefix(r.URL.Path, oracleBudgetPath):
			_, _ = w.Write([]byte(`[{"id":"b1","displayName":"cap","amount":50,"resetPeriod":"MONTHLY","actualSpend":5,"forecastedSpend":20,"timeSpendComputed":"2026-11-10T22:00:00Z"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	r := NewOracleReader(ocisign.Signer{KeyID: "t/u/f", Key: key, AllowInsecure: true}, "ocid1.tenancy.oc1..x", srv.URL, srv.URL, fixedCfg())
	rep, err := r.Spend(context.Background(), cloudspend.SpendQuery{AccountID: "a"})
	if err != nil || rep.Totals[0].Amount != 5 || len(rep.ByService) != 2 || rep.DataAsOf == nil {
		t.Fatalf("rep %+v err %v", rep, err)
	}
	if usageReqs[0].Granularity != "DAILY" || !strings.HasSuffix(usageReqs[0].TimeStarted, "T00:00:00Z") {
		t.Fatalf("request %+v", usageReqs[0])
	}
	fc, err := r.Forecast(context.Background(), cloudspend.SpendQuery{AccountID: "a"})
	if err != nil || fc.Source != cloudspend.ForecastProvider || fc.Amount != 1 {
		t.Fatalf("fc %+v err %v", fc, err)
	}
	b, err := r.Budgets(context.Background(), cloudspend.SpendQuery{})
	if err != nil || len(b) != 1 || b[0].ForecastedSpend != 20 || b[0].DataAsOf == nil {
		t.Fatalf("budgets %+v err %v", b, err)
	}
}

func TestOracleErrorKeepsOnlyStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"NotAuthorized","message":"ocid1.tenancy.oc1..secret"}`))
	}))
	defer srv.Close()
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	r := NewOracleReader(ocisign.Signer{KeyID: "t/u/f", Key: key, AllowInsecure: true}, "t", srv.URL, srv.URL, fixedCfg())
	_, err := r.Spend(context.Background(), cloudspend.SpendQuery{})
	if err == nil || strings.Contains(err.Error(), "ocid1") || cloudspend.ErrorCode(err) != "auth" {
		t.Fatalf("err %v code %s", err, cloudspend.ErrorCode(err))
	}
}

func TestOracleBudgetsFillCurrencyFromUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, oracleUsagePath):
			_, _ = w.Write([]byte(`{"items":[{"service":"Compute","computedAmount":4,"currency":"EUR"}]}`))
		case strings.HasPrefix(r.URL.Path, oracleBudgetPath):
			_, _ = w.Write([]byte(`[{"id":"b1","displayName":"cap","amount":50},{"id":"b2","displayName":"own","amount":5,"currency":"GBP"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	r := NewOracleReader(ocisign.Signer{KeyID: "t/u/f", Key: key, AllowInsecure: true}, "ocid1.tenancy.oc1..x", srv.URL, srv.URL, fixedCfg())
	b, err := r.Budgets(context.Background(), cloudspend.SpendQuery{})
	if err != nil || len(b) != 2 || b[0].Currency != "EUR" || b[1].Currency != "GBP" {
		t.Fatalf("budgets %+v err %v", b, err)
	}
}
