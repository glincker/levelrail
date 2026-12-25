package docker

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestReadPushStream(t *testing.T) {
	t.Parallel()
	a, b := "sha256:"+strings.Repeat("a", 64), "sha256:"+strings.Repeat("b", 64)
	line := `{"status":"keep-1: digest: ` + a + ` size: 528"}`
	cases := []struct{ name, stream, want string }{
		{"aux", `{"status":"Pushed"}` + line + `{"aux":{"Tag":"keep-1","Digest":"` + b + `","Size":528}}`, b},
		{"status line only", `{"status":"Pushed","id":"1"}` + line, a},
		{"no digest", `{"status":"Pushed"}`, ""},
		{"error after the digest", line + `{"error":"denied"}`, ""},
	}
	for _, c := range cases {
		got, err := readPushStream("reg.example.com/x:keep-1", strings.NewReader(c.stream))
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s = %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

func TestInspectImageDetails_ConfigDigestPerImageStore(t *testing.T) {
	id := "sha256:" + strings.Repeat("a", 64)
	other := "sha256:" + strings.Repeat("b", 64)
	cases := []struct{ name, extra, want string }{
		{"config id", `"RepoDigests":["reg.example.com/x@` + other + `"]`, id},
		{"manifest id", `"Descriptor":{"digest":"` + id + `"}`, ""},
		{"manifest id without a descriptor", `"RepoDigests":["reg.example.com/x@` + id + `"]`, ""},
	}
	for _, c := range cases {
		client := fakeDaemon(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"Id":"` + id + `","Architecture":"arm","Variant":"v7","Os":"linux",` + c.extra + `}`))
		})
		d, err := client.InspectImageDetails(context.Background(), "x")
		if err != nil || d.ConfigDigest != c.want || d.Variant != "v7" {
			t.Errorf("%s = %+v, %v, want config digest %q", c.name, d, err, c.want)
		}
	}
}
