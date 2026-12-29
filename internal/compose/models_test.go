package compose

import (
	"reflect"
	"testing"
)

func TestParseModelUses(t *testing.T) {
	f, err := Parse([]byte(`
services:
  app:
    image: a:1
    models:
      - llm
  worker:
    image: w:1
    models:
      llm:
        endpoint_var: AI_URL
        model_var: AI_MODEL
models:
  llm:
    model: ai/smollm2
`))
	if err != nil {
		t.Fatal(err)
	}
	want := []ModelUse{
		{Service: "app", Key: "llm", Ref: "ai/smollm2"},
		{Service: "worker", Key: "llm", Ref: "ai/smollm2", EndpointVar: "AI_URL", ModelVar: "AI_MODEL"},
	}
	if !reflect.DeepEqual(f.ModelUses, want) {
		t.Fatalf("uses = %+v", f.ModelUses)
	}
}

func TestParseModelUsesIgnoredSettings(t *testing.T) {
	f, err := Parse([]byte("services:\n  web:\n    image: nginx:1.27\n    models: [llm]\nmodels:\n  llm:\n    model: ai/smollm2\n    runtime_flags: [\"--x\"]\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.ModelUses) != 1 || len(f.ModelUses[0].Ignored) != 1 || f.ModelUses[0].Ignored[0] != "runtime_flags" {
		t.Fatalf("uses = %+v", f.ModelUses)
	}
	for _, n := range f.Notices() {
		if n.Key == "models" {
			t.Fatalf("notice = %q", n.Message)
		}
	}
}
