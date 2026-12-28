package compose

import "testing"

func TestInlineConfigsBecomeFiles(t *testing.T) {
	f, err := Parse([]byte(`services:
  app:
    image: nginx:1.27
    configs:
      - source: site
        target: /etc/app/site.conf
        mode: 0440
configs:
  site:
    content: |
      listen 80;
`))
	if err != nil {
		t.Fatal(err)
	}
	ds, _, err := ToDesiredServices("a", f)
	if err != nil {
		t.Fatal(err)
	}
	got := ds[0].Files
	if len(got) != 1 || got[0].Path != "/etc/app/site.conf" || got[0].Mode != "0440" || got[0].Content != "listen 80;\n" {
		t.Fatalf("files = %+v", got)
	}
}

func TestFileConfigsArePrompted(t *testing.T) {
	f, err := Parse([]byte("services:\n  app:\n    image: nginx\n    configs: [site]\nconfigs:\n  site:\n    file: ./site.conf\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	missing := f.FillSourced(nil, nil)
	if len(missing) != 1 || missing[0].Name != "CONFIG_SITE" || !missing[0].Multiline {
		t.Fatalf("missing = %+v", missing)
	}
	if got := f.FillSourced(map[string]string{"CONFIG_SITE": "listen 80;"}, nil); len(got) != 0 {
		t.Fatalf("missing = %+v", got)
	}
	if file := f.Services["app"].Files[0]; file.Content != "listen 80;" || !file.Secret {
		t.Fatalf("file = %+v", file)
	}
}

func TestEnvironmentSecretKeptOrAsked(t *testing.T) {
	f, err := Parse([]byte("services:\n  app:\n    image: nginx\n    secrets: [token]\nsecrets:\n  token:\n    environment: API_TOKEN\n"))
	if err != nil {
		t.Fatal(err)
	}
	if missing := f.FillSourced(nil, nil); len(missing) != 1 || missing[0].Name != "API_TOKEN" {
		t.Fatalf("missing = %+v", missing)
	}
	kept := func(_, _ string) bool { return true }
	if missing := f.FillSourced(nil, kept); len(missing) != 0 {
		t.Fatalf("missing = %+v", missing)
	}
	if got := f.Services["app"].Files[0].Content; got != RedactedSecretMarker {
		t.Fatalf("content = %q", got)
	}
}
