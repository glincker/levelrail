package objectstore

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAdminRequests(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.RequestURI()+" "+r.Header.Get("x-vgw-owner")+" "+string(body))
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/list-users":
			_, _ = io.WriteString(w, `<ListUserAccountsResult><Accounts><Access>a1</Access></Accounts><Accounts><Access>a2</Access></Accounts></ListUserAccountsResult>`)
		case "/list-buckets":
			_, _ = io.WriteString(w, `<ListBucketsResult><Buckets><Name>b1</Name><Owner>a1</Owner></Buckets></ListBucketsResult>`)
		case "/delete-user":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>XAdminNoSuchUser</Code><Message>echo sekret</Message></Error>`)
		}
	}))
	defer srv.Close()

	a := &Admin{Endpoint: srv.URL, Root: Account{Access: "root", Secret: "rootsecret"}}
	ctx := context.Background()
	accounts, err := a.ListAccounts(ctx)
	if err != nil || len(accounts) != 2 || accounts[1] != "a2" {
		t.Fatalf("ListAccounts() = %v, %v", accounts, err)
	}
	buckets, err := a.ListBuckets(ctx)
	if err != nil || len(buckets) != 1 || buckets[0] != (BucketOwner{Name: "b1", Owner: "a1"}) {
		t.Fatalf("ListBuckets() = %v, %v", buckets, err)
	}
	if err := a.CreateBucket(ctx, "b2", "a2"); err != nil {
		t.Fatalf("CreateBucket() error = %v", err)
	}
	if got[2] != "PATCH /b2/create a2 " {
		t.Errorf("create request = %q", got[2])
	}
	err = a.DeleteAccount(ctx, "a1")
	if err == nil || !strings.Contains(err.Error(), "XAdminNoSuchUser") || strings.Contains(err.Error(), "sekret") {
		t.Errorf("DeleteAccount() error = %v, want code only", err)
	}
}

func TestLoopbackClientRefusesOtherHosts(t *testing.T) {
	_, err := NewLoopbackClient().Get("http://192.0.2.1:7070/") //nolint:noctx // the dial is refused before any request
	if err == nil || !strings.Contains(err.Error(), "non-loopback") {
		t.Fatalf("Get() error = %v, want refusal", err)
	}
}
