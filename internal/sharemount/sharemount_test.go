package sharemount

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeStore struct {
	share           store.NetworkShare
	mounts          []store.AppShareMount
	status, message string
}

func (f *fakeStore) ListAppShareMounts(context.Context, string) ([]store.AppShareMount, error) {
	return f.mounts, nil
}

func (f *fakeStore) GetNetworkShare(context.Context, string) (store.NetworkShare, error) {
	return f.share, nil
}

func (f *fakeStore) SetAppShareMountStatus(_ context.Context, _, _, status, message, _ string) error {
	f.status, f.message = status, message
	return nil
}

type fakeSecrets string

func (s fakeSecrets) Resolve(context.Context, string, string) (string, error) { return string(s), nil }

type fakeRuntime struct {
	docker.Runtime
	got docker.ShareVolume
	err error
}

func (f *fakeRuntime) EnsureShareVolume(_ context.Context, v docker.ShareVolume) error {
	f.got = v
	return f.err
}

func TestEnsureAll(t *testing.T) {
	const password = "p@ss,word"
	st := &fakeStore{
		share:  store.NetworkShare{ID: "ns_1", Name: "nas", Protocol: "cifs", Host: "nas.lan", RemotePath: "/media", Username: "svc", Revision: 1},
		mounts: []store.AppShareMount{{ServiceName: "web", Name: "m", ShareID: "ns_1", ContainerPath: "/data", Subpath: "photos", ReadOnly: true}},
	}
	rt := &fakeRuntime{}
	mounts, err := New(st, fakeSecrets(password)).EnsureAll(context.Background(), rt, "web")
	if err != nil {
		t.Fatalf("EnsureAll() error = %v", err)
	}
	want := docker.VolumeMount{Name: rt.got.Name, ContainerPath: "/data", ReadOnly: true, NoCopy: true}
	if len(mounts) != 1 || mounts[0] != want || st.status != store.ShareMountReady {
		t.Fatalf("mounts = %+v, status = %q", mounts, st.status)
	}
	if rt.got.Address != "nas.lan:445" || rt.got.DriverOpts["device"] != "//nas.lan/media/photos" || !strings.HasSuffix(rt.got.DriverOpts["o"], ",ro") {
		t.Fatalf("share volume = address %q device %q", rt.got.Address, rt.got.DriverOpts["device"])
	}

	st.share.Revision = 2
	if next := VolumeName(st.share, st.mounts[0]); next == rt.got.Name {
		t.Fatal("an edited share must get a new volume name")
	}

	rt.err = errors.New("mount failed: username=svc,password=p@ss,,word,vers=3.0 and p@ss,word")
	_, err = New(st, fakeSecrets(password)).EnsureAll(context.Background(), rt, "web")
	if err == nil || st.status != store.ShareMountError {
		t.Fatalf("want a recorded error, got err = %v status = %q", err, st.status)
	}
	for _, text := range []string{err.Error(), st.message} {
		if strings.Contains(text, "p@ss") || strings.Contains(text, "word,") {
			t.Fatalf("password leaked: %s", text)
		}
	}
}

func TestEnsureNeedsCapableNodeAndKey(t *testing.T) {
	st := &fakeStore{
		share:  store.NetworkShare{ID: "ns_1", Protocol: "cifs", Host: "nas", RemotePath: "/m", Username: "u"},
		mounts: []store.AppShareMount{{ServiceName: "web", Name: "m", ShareID: "ns_1", ContainerPath: "/data"}},
	}
	if _, err := New(st, nil).EnsureAll(context.Background(), &fakeRuntime{}, "web"); err == nil || !strings.Contains(err.Error(), "master key") {
		t.Fatalf("missing key: err = %v", err)
	}
	var plain struct{ docker.Runtime }
	if _, err := New(st, nil).EnsureAll(context.Background(), plain, "web"); err == nil || !strings.Contains(err.Error(), "cannot mount") {
		t.Fatalf("plain runtime: err = %v", err)
	}
}

func TestAddressHonorsPortOption(t *testing.T) {
	got := Address(store.NetworkShare{Protocol: "nfs", Host: "nas", MountOptions: "soft, port=12049"})
	if got != "nas:12049" {
		t.Fatalf("Address() = %q", got)
	}
}
