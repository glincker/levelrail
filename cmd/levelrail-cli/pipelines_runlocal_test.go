package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
)

func TestRunLocalRefusesBeforeDocker(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "ci.yaml")
	body := "version: 1\nname: ci\njobs:\n  test:\n    image: alpine\n    steps:\n      - run: echo ${{ secrets.TOKEN }}\n  ship:\n    image: alpine\n    needs: [test]\n    steps:\n      - uses: deploy\n        with: {service: web, image: x}\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	connect := func() (pipeline.LocalDocker, error) { return nil, errors.New("docker must not be reached") }
	for job, want := range map[string]string{"ship": "cannot run locally", "test": "TOKEN (not provided)"} {
		var out, errOut bytes.Buffer
		o := runLocalOptions{file: file, job: job, dir: dir}
		if got := runLocal("cli", o, connect, nil, &out, &errOut, envMap()); got != exitValidation || !strings.Contains(errOut.String(), want) {
			t.Errorf("%s: exit %d, %s", job, got, errOut.String())
		}
	}
}
