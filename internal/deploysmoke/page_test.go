package deploysmoke

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestCheckPage_StoresNoTokenFromAPath(t *testing.T) {
	t.Parallel()
	token := strings.Repeat("9f86d081", 3)
	page := `<link rel="stylesheet" href="/x/` + token + `/site.css"><a href="http://old.example.com/x/` + token + `?k=1">old</a>`
	var asked []string
	fetch := func(_ context.Context, path, _ string, _ int64) (Fetched, error) {
		asked = append(asked, path)
		if path == "/" {
			return Fetched{Status: http.StatusOK, Type: "text/html", Body: []byte(page)}, nil
		}
		return Fetched{Status: http.StatusOK, Type: "text/css", Body: []byte("a{}")}, nil
	}

	got := CheckPage(context.Background(), fetch, []string{"web.example.com"}, PageLimits{MaxAssets: 5, MaxPageBytes: 1000, MaxAssetBytes: 1000, MaxRefs: 5})

	if !slices.Contains(asked, "/x/"+token+"/site.css") {
		t.Errorf("the real path was not read: %q", asked)
	}
	if len(got.Assets) != 1 || got.Assets[0].Path != "/x/:id/site.css" || !got.Assets[0].Measured {
		t.Errorf("assets = %+v", got.Assets)
	}
	if len(got.Insecure) != 1 || got.Insecure[0].URL != "http://old.example.com/x/:id" {
		t.Errorf("insecure = %+v", got.Insecure)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), token) {
		t.Errorf("the report holds the token: %s", raw)
	}
}
