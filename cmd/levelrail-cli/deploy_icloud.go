package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/glincker/levelrail/internal/sourceupload"
)

const icloudShown = 10

// datalessFile is a var so tests can mark a file as not downloaded.
var datalessFile = isDataless

var errICloudDeclined = errors.New("cancelled, nothing uploaded")

// fetchICloudFiles downloads planned files that are only in iCloud before anything is packed, so a
// slow download is explained and a failed one never ends in a partial project.
func fetchICloudFiles(ctx context.Context, w io.Writer, stdin io.Reader, ask, dryRun bool, plan sourceupload.Plan) error {
	// ref: fc4660b36df6
	var missing []sourceupload.File
	var total int64
	for _, f := range plan.Files {
		if datalessFile(filepath.Join(plan.Root, filepath.FromSlash(f.Path))) {
			missing = append(missing, f)
			total += f.Size
		}
	}
	if len(missing) == 0 {
		return nil
	}
	_, _ = fmt.Fprintf(w, "%d files (%s) are only in iCloud and will be downloaded now. In Finder, Keep Downloaded on this folder avoids it.\n", len(missing), humanBytes(total))
	if dryRun {
		return nil
	}
	if ask {
		if !askYes(bufio.NewReader(stdin), w, "Download them now?") {
			return errICloudDeclined
		}
	}
	for i, f := range missing {
		if err := readThrough(ctx, filepath.Join(plan.Root, filepath.FromSlash(f.Path))); err != nil {
			names := make([]string, 0, icloudShown)
			for _, m := range missing[i:min(len(missing), i+icloudShown)] {
				names = append(names, m.Path)
			}
			return fmt.Errorf("could not download %d files from iCloud (%w), check the network. Nothing was uploaded: %s", len(missing)-i, err, strings.Join(names, ", "))
		}
	}
	return nil
}

// readThrough reads a whole file, which makes macOS download it.
func readThrough(ctx context.Context, path string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f, err := os.Open(path) //nolint:gosec // a file of the folder being uploaded
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(io.Discard, f)
	return err
}
