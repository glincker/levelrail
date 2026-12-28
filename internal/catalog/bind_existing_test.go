package catalog

import (
	"strings"
	"testing"
)

func TestBindExisting(t *testing.T) {
	b := DatabaseBinding{Engine: "postgres", Service: "db", Env: map[string]map[string]string{"web": {"DB_HOST": "host", "DB_PASS": "password"}}}
	body := "services:\n  web:\n    image: x\n    depends_on: [db]\n    environment:\n      - DB_HOST=db\n      - DB_PASS=secret\n  db:\n    image: postgres\n"
	out, err := b.BindExisting([]byte(body), func(f string) (string, bool) { return "new-" + f, true })
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{"DB_HOST: new-host", "DB_PASS: new-password"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if strings.Contains(got, "image: postgres") {
		t.Errorf("bundled database kept: %s", got)
	}
}
