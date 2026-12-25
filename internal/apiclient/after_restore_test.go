package apiclient

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func TestKeepAfterRestoreSendsLongListsInParts(t *testing.T) {
	var sizes []int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Items []AfterRestoreRef `json:"items"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		sizes = append(sizes, len(body.Items))
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if err := NewClient(srv.URL, "token").KeepAfterRestore(context.Background(), make([]AfterRestoreRef, 1001)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sizes, []int{500, 500, 1}) {
		t.Fatalf("sizes = %v", sizes)
	}
}
