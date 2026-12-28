package appwizard

import "testing"

func TestDetectTestGate(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		last  string
	}{
		{"npm", map[string]string{"package.json": `{"scripts":{"test":"vitest run"}}`, "package-lock.json": "{}"}, "npm test"},
		{"npm placeholder", map[string]string{"package.json": `{"scripts":{"test":"echo \"Error: no test specified\" && exit 1"}}`}, ""},
		{"go", map[string]string{"go.mod": "module x\n\ngo 1.23\n"}, "go test ./..."},
		{"pytest", map[string]string{"requirements.txt": "flask\npytest==8.0\n"}, "pytest"},
		{"make variable is not a target", map[string]string{"Makefile": "test := 1\n"}, ""},
		{"nothing", map[string]string{"README.md": "x"}, ""},
	}
	for _, c := range cases {
		p, ok := DetectTestGate(func(n string) (string, bool) { v, ok := c.files[n]; return v, ok })
		got := ""
		if ok {
			got = p.Commands[len(p.Commands)-1]
		}
		if got != c.last {
			t.Errorf("%s: last command = %q, want %q", c.name, got, c.last)
		}
	}
}
