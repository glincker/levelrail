package envrules

import (
	"slices"
	"strings"
	"testing"
)

func TestHints(t *testing.T) {
	cases := []struct {
		key, value string
		want       []Code
	}{
		{"DATABASE_URL", "postgres://u:pw@localhost:5432/db", []Code{CodeLoopback}},
		{"REDIS_HOST", "127.0.0.1", []Code{CodeLoopback}},
		{"DSN", "host=localhost port=5432", []Code{CodeLoopback}},
		{"HOST", "0.0.0.0", nil},
		{"HOST", "127.0.0.1", nil},
		{"BIND_ADDR", "127.0.0.1:8080", nil},
		{"DATABASE_URL", "postgres://u:pw@db:5432/app", nil},
		{"API_KEY", "changeme", []Code{CodePlaceholder}},
		{"API_KEY", "your_api_key", []Code{CodePlaceholder}},
		{"API_KEY", `"abc123"`, []Code{CodeQuoted}},
		{"CONFIG", `{"a":"b"}`, nil},
		{"GREETING", "it's fine", nil},
		{"DATABASE_URL", "postgres://u:s3cr@t@db/app", []Code{CodeURLEncoding}},
		{"DATABASE_URL", "postgres://u:s3c#rt@db/app", []Code{CodeURLEncoding}},
		{"DATABASE_URL", "postgres://u:s3c/rt@db/app", []Code{CodeURLEncoding}},
		{"DATABASE_URL", "postgres://u:s3c%40rt@db/app", nil},
		{"CALLBACK_URL", "https://example.com:8443/in?mail=a@example.com", nil},
	}
	for _, c := range cases {
		var got []Code
		for _, i := range Hints(c.key, c.value, nil) {
			got = append(got, i.Code)
			if strings.Contains(i.Message, "s3c") || strings.Contains(i.Message, "abc123") {
				t.Errorf("%s: message repeats the value: %s", c.key, i.Message)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s case %v: codes = %v", c.key, c.want, got)
		}
	}
	res := Validate(map[string]string{"DB_HOST": "localhost"}, Existing{DatabaseHosts: []string{"levelrail-db-main"}}, DefaultPolicy(), Options{})
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0].Message, "levelrail-db-main") {
		t.Fatalf("warnings = %+v, want the linked database host named", res.Warnings)
	}
}
