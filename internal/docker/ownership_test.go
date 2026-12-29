package docker

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/mount"
)

func TestCleanupLeavesWhatItCannotProveIsOurs(t *testing.T) {
	ours, theirs, other := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	var deleted []string
	c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete:
			deleted = append(deleted, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			if strings.Contains(r.URL.Path, "/images/") {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/images/json"):
			_, _ = w.Write([]byte(`[{"Id":"ourimage","Labels":{"levelrail.image.built":"me"}},{"Id":"otherinstance","Labels":{"levelrail.image.built":"you"}},{"Id":"legacyimage","Labels":{"levelrail.image.built":"true"}},{"Id":"foreignimage","Labels":{"com.other":"x"}},{"Id":"pulledimage"}]`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[{"Name":"` + ours + `","Labels":{"test.instance":"me"}},{"Name":"` + theirs + `"},{"Name":"` + other + `","Labels":{"test.instance":"you","levelrail.volume.anonymous":"true"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	c.instanceLabelKey, c.instanceLabelValue = "test.instance", "me"

	if _, err := c.PruneDanglingImages(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.PruneAnonymousVolumes(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"ourimage", ours}; !slices.Equal(deleted, want) {
		t.Errorf("deleted = %v, want %v", deleted, want)
	}
	unowned, err := c.ListUnownedAnonymousVolumes(context.Background())
	if err != nil || len(unowned) != 2 {
		t.Errorf("unowned = %+v, %v, want the two foreign volumes", unowned, err)
	}
}

func TestPruneKeepingSparesKeptImagesAndVolumes(t *testing.T) {
	keptVol, oldVol := strings.Repeat("a", 64), strings.Repeat("b", 64)
	var deleted []string
	c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodDelete:
			deleted = append(deleted, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
			if strings.Contains(r.URL.Path, "/images/") {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case strings.HasSuffix(r.URL.Path, "/images/json"):
			_, _ = w.Write([]byte(`[{"Id":"keptimage","Labels":{"levelrail.image.built":"me"}},{"Id":"oldimage","Labels":{"levelrail.image.built":"me"}}]`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		case strings.HasSuffix(r.URL.Path, "/volumes"):
			_, _ = w.Write([]byte(`{"Volumes":[{"Name":"` + keptVol + `","Labels":{"test.instance":"me"}},{"Name":"` + oldVol + `","Labels":{"test.instance":"me"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	c.instanceLabelKey, c.instanceLabelValue = "test.instance", "me"

	c.PruneKeeping(context.Background(), PruneKeep{
		ImageKept:  func(r ImageRecord) bool { return r.ID == "keptimage" },
		VolumeKept: func(name string) bool { return name == keptVol },
	})
	if want := []string{"oldimage", oldVol}; !slices.Equal(deleted, want) {
		t.Errorf("deleted = %v, want %v", deleted, want)
	}
}

func TestImageOwnedNeedsAKnownInstance(t *testing.T) {
	labels := map[string]string{ImageBuiltLabel: "me"}
	if !(ImageRecord{Labels: labels, Instance: "me"}).Owned() {
		t.Error("an image this instance built must be owned")
	}
	for _, r := range []ImageRecord{{Labels: labels}, {Labels: labels, Instance: "you"}, {Instance: "me"}, {}} {
		if r.Owned() {
			t.Errorf("%+v is owned, want left alone", r)
		}
	}
	if LevelrailOwned(labels) {
		t.Error("a container that only inherited the image label must not be ours")
	}
}

func TestLabelImageVolumes(t *testing.T) {
	c := fakeDockerClient(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/json") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Id":"x","Config":{"Volumes":{"/data":{},"/named/":{},"/tmp":{}}}}`))
	})
	hc := &container.HostConfig{
		Mounts: []mount.Mount{{Type: mount.TypeVolume, Source: "app-web-named", Target: "/named"}},
		Tmpfs:  map[string]string{"/tmp": ""},
	}
	c.labelImageVolumes(context.Background(), "img", hc)
	if len(hc.Mounts) != 2 || hc.Mounts[1].Target != "/data" || hc.Mounts[1].Source != "" ||
		hc.Mounts[1].VolumeOptions.Labels[AnonymousVolumeLabel] != "true" {
		t.Errorf("mounts = %+v, want one labelled unnamed volume at /data only", hc.Mounts)
	}
}
