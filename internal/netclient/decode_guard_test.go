package netclient

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

var unbounded = regexp.MustCompile(`(json\.NewDecoder|io\.ReadAll)\((\w+\.)*(resp|res|response|rsp)\.Body\)`)

// decodeExempt lists callers that only talk to this product or this host.
var decodeExempt = map[string]string{
	"api/schedule_spread.go": "replays our own handler",
	"preview/cdp.go":         "local headless browser",
	"chaos/live/stack.go":    "test harness",
}

func TestOutboundDecodesAreBounded(t *testing.T) {
	if !unbounded.MatchString("json.NewDecoder(resp.Body).Decode(&v)") {
		t.Fatal("guard pattern matches nothing")
	}
	root := os.DirFS("..")
	err := fs.WalkDir(root, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		// apiclient reads our own server.
		if strings.HasPrefix(path, "apiclient/") || decodeExempt[path] != "" {
			return nil
		}
		src, err := fs.ReadFile(root, path)
		if err == nil && unbounded.Match(src) {
			t.Errorf("%s decodes a response without a limit: use netclient.DecodeJSON", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
