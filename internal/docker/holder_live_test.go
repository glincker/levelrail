package docker

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"strconv"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/docker/docker/api/types/image"
)

// TestImageHolder_Live_SurvivesImagePrune runs the prune of `docker image prune -a`,
// narrowed by a unique label so nothing else on the daemon is ever a candidate.
func TestImageHolder_Live_SurvivesImagePrune(t *testing.T) {
	if testing.Short() {
		t.Skip("live Docker test")
	}
	c := liveClient(t)
	ctx := context.Background()
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	label := "levelrail-test-holder=" + run
	c.instanceLabelKey, c.instanceLabelValue = testInstanceKey, "test-"+run
	importImage := func(ref, marker string) string {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		if err := tw.WriteHeader(&tar.Header{Name: marker, Mode: 0o600}); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		resp, err := c.cli.ImageImport(ctx, image.ImportSource{Source: &buf, SourceName: "-"}, ref, image.ImportOptions{Changes: []string{"LABEL " + label, "VOLUME /data"}})
		if err != nil {
			t.Fatalf("import %s: %v", ref, err)
		}
		_, _ = io.Copy(io.Discard, resp)
		_ = resp.Close()
		t.Cleanup(func() { _, _ = c.cli.ImageRemove(context.Background(), ref, image.RemoveOptions{Force: true}) })
		id, err := c.InspectImageID(ctx, ref)
		if err != nil || id == "" {
			t.Fatalf("inspect %s = %q, %v", ref, id, err)
		}
		return id
	}
	held := "levelrail-test-holder/held:" + run
	loose := "levelrail-test-holder/loose:" + run
	heldID := importImage(held, "held")
	importImage(loose, "loose")

	name := HolderName("levelrail-test", "web", run)
	t.Cleanup(func() { _ = c.RemoveImageHolder(context.Background(), name) })
	for range 2 { // a second create of the same holder is a no-op
		if err := c.CreateImageHolder(ctx, HolderSpec{Name: name, Image: held, App: "web", DeployID: run}); err != nil {
			t.Fatalf("create holder: %v", err)
		}
	}
	if list, err := c.ListImageHolders(ctx); err != nil || len(list) != 1 || list[0].Name != name {
		t.Fatalf("listed holders = %+v, %v; want %s", list, err, name)
	}
	info, err := c.cli.ContainerInspect(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	if info.State.Status != container.StateCreated || string(info.HostConfig.NetworkMode) != "none" {
		t.Fatalf("holder state %s network %s", info.State.Status, info.HostConfig.NetworkMode)
	}
	for _, m := range info.Mounts {
		if m.Type == "volume" {
			t.Fatalf("holder created a volume: %+v", m)
		}
	}

	f := filters.NewArgs(filters.Arg("dangling", "false"), filters.Arg("label", label))
	if _, err := c.cli.ImagesPrune(ctx, f); err != nil {
		t.Fatalf("prune: %v", err)
	}
	if id, err := c.InspectImageID(ctx, held); err != nil || id != heldID {
		t.Fatalf("held image after prune = %q, %v; want %q", id, err, heldID)
	}
	if id, _ := c.InspectImageID(ctx, loose); id != "" {
		t.Fatalf("unheld image survived the prune, so the test proves nothing: %q", id)
	}

	// A system prune removes stopped containers first, which takes the protection with it.
	if err := c.RemoveImageHolder(ctx, name); err != nil {
		t.Fatalf("remove holder: %v", err)
	}
	if _, err := c.cli.ImagesPrune(ctx, f); err != nil {
		t.Fatalf("second prune: %v", err)
	}
	if id, _ := c.InspectImageID(ctx, held); id != "" {
		t.Fatalf("image survived without its holder: %q", id)
	}
}
