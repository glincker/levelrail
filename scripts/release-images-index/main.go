// Command release-images-index prints the signed-image id index for a release.
// The release workflow signs its output as images.json.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/brand"
	"github.com/glincker/levelrail/internal/bundle"
)

func main() {
	version := flag.String("version", "", "release tag, for example v1.7.5")
	arch := flag.String("arch", "amd64,arm64", "comma separated architectures")
	out := flag.String("out", "images.json", "file to write")
	flag.Parse()
	br, err := brand.LoadEmbedded()
	var b []byte
	if err == nil {
		b, err = bundle.BuildImagesIndex(context.Background(), bundle.ExecDocker, br.RepoSlug(), br.AgentName(), *version, strings.Split(*arch, ","))
	}
	if err == nil {
		err = os.WriteFile(*out, append(b, '\n'), 0o644) //nolint:gosec // public release file
	}
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
