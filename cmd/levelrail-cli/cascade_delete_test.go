package main

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestCascadePartialReportsRealCodeAndItems(t *testing.T) {
	res := apiclient.CascadeDeleteResult{Status: "partial", DeletedApps: []string{"a"}, Failed: []apiclient.CascadeDeleteFailure{{Kind: "app", Name: "b", Error: "held"}}}
	err := deleteMaybeCascade(context.Background(), true, nil, func(context.Context) (apiclient.CascadeDeleteResult, error) { return res, nil })
	var out, errw bytes.Buffer
	if code := reportError(&out, &errw, true, err); code != exitAPIError {
		t.Fatalf("exit = %d, want %d", code, exitAPIError)
	}
	var got jsonError
	if e := json.Unmarshal(out.Bytes(), &got); e != nil {
		t.Fatal(e)
	}
	if got.Code != errCodePartial || got.Result == nil {
		t.Fatalf("json error = %+v, want code %q with per item result", got, errCodePartial)
	}
}
