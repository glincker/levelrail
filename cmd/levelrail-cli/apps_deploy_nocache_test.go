package main

import "testing"

func TestRun_AppsDeployNoCacheSendsNoCache(t *testing.T) {
	var built map[string]any
	srv := sourceDeployServer(t, &built)
	runCLIExpectOK(t, []string{"apps", "deploy", "web", "--latest", "--no-cache", "--api-url", srv.URL})
	if built["no_cache"] != true {
		t.Errorf("build body = %v, want no_cache true", built)
	}
}

func TestRun_AppsDeployNoCacheRefusedWithoutSourceBuild(t *testing.T) {
	for _, args := range [][]string{
		{"--image", "img:v2"},
		{"--from-cache"},
		{},
	} {
		var built map[string]any
		srv := sourceDeployServer(t, &built)
		all := append([]string{"apps", "deploy", "web", "--no-cache", "--api-url", srv.URL}, args...)
		if code, _, _ := runCLI(all...); code == exitOK || built != nil {
			t.Errorf("%v: code = %d built = %v, want a refusal and no build", args, code, built)
		}
	}
}
