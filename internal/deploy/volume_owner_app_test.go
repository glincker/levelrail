package deploy

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type listStore struct{ all []store.DesiredService }

func (l listStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return l.all, nil
}

func TestCheckVolumeOwnersSharedInApp(t *testing.T) {
	vol := []store.ServiceVolume{{Name: "app-kt-certs-tls", ContainerPath: "/tls"}}
	cases := []struct {
		name    string
		stored  []store.DesiredService
		d       store.DesiredService
		wantErr bool
	}{
		{"sibling of same app may share", []store.DesiredService{{Name: "kt-certs", AppID: "kt", Volumes: vol}}, store.DesiredService{Name: "kt-k1", AppID: "kt", Volumes: vol}, false},
		{"other app is refused", []store.DesiredService{{Name: "kt-certs", AppID: "kt", Volumes: vol}}, store.DesiredService{Name: "zz-k1", AppID: "zz", Volumes: vol}, true},
		{"no app id is refused", []store.DesiredService{{Name: "kt-certs", Volumes: vol}}, store.DesiredService{Name: "kt-k1", Volumes: vol}, true},
	}
	for _, tc := range cases {
		err := checkVolumeOwners(context.Background(), listStore{tc.stored}, tc.d)
		if got := errors.Is(err, ErrVolumeNameClaimed); got != tc.wantErr {
			t.Errorf("%s: claimed=%v err=%v", tc.name, got, err)
		}
	}
}
