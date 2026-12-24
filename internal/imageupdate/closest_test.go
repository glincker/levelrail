package imageupdate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestClosestTags(t *testing.T) {
	t.Parallel()
	nginx := []string{"latest", "1.28", "1.29", "1.27", "1", "1.29.3", "1.29-alpine", "1.28-alpine", "alpine", "stable"}
	postgres := []string{"17", "17-alpine", "16-alpine", "17-alpine3.20", "17-bookworm", "latest"}
	many := make([]string, 0, 10_000)
	for i := range 10_000 {
		many = append(many, "2."+strconv.Itoa(i))
	}
	for _, tt := range []struct {
		name, want string
		tags, got  []string
	}{
		{"wrong version", "1.99", nginx, []string{"1.29", "1.28", "latest"}},
		{"same suffix first", "1.99-alpine", nginx, []string{"1.29-alpine", "1.28-alpine", "1.29"}},
		{"wrong suffix", "17-alpne", postgres, []string{"17-alpine", "16-alpine", "17-alpine3.20"}},
		{"word typo", "stabel", nginx, []string{"stable"}},
		{"nothing alike", "production", nginx, nil},
		{"unprintable and long names dropped", "1.99", []string{"1.98\x1b[31m", "1." + strings.Repeat("9", 80), "1.2"}, []string{"1.2"}},
		{"ten thousand", "2.99999", many, []string{"2.9999", "2.9998", "2.9997"}},
		{"no tags", "1.99", nil, nil},
	} {
		if got := ClosestTags(tt.want, tt.tags); !slices.Equal(got, tt.got) {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.got)
		}
	}
}

func TestSuggestTagsCapsTheWholeWalk(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name           string
		pages, perPage int
		pad            int
		wantErr        bool
	}{
		{"within the caps", 2, 5_000, 0, false},
		{"too many tags across pages", 3, 8_000, 0, true},
		{"too many bytes across pages", 2, 5_000, 1_000, true},
	} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			page, _ := strconv.Atoi(r.URL.Query().Get("page"))
			tags := make([]string, tt.perPage)
			for i := range tags {
				tags[i] = fmt.Sprintf("1.%d%s", page*tt.perPage+i, strings.Repeat("x", tt.pad))
			}
			if page+1 < tt.pages {
				w.Header().Set("Link", fmt.Sprintf(`<%s?page=%d>; rel="next"`, r.URL.Path, page+1))
			}
			_ = json.NewEncoder(w).Encode(map[string][]string{"tags": tags})
		}))
		got, err := HTTPTagLister{Client: srv.Client()}.SuggestTags(context.Background(), strings.TrimPrefix(srv.URL, "https://")+"/web:1.99999", nil)
		srv.Close()
		if (err != nil) != tt.wantErr || (len(got) == 0) != tt.wantErr {
			t.Errorf("%s: tags = %q, err = %v", tt.name, got, err)
		}
	}
}
