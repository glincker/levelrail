package rollbackref

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type remoteAppStore struct{ Store }

func (remoteAppStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return []store.DesiredService{{Name: "web", Image: "web:1", NodeID: "n2"}}, nil
}
func (remoteAppStore) ListAllRollbackPins(context.Context) ([]store.RollbackPin, error) {
	return nil, nil
}
func (remoteAppStore) ListImageIntegrity(context.Context) ([]store.ImageIntegrity, error) {
	return nil, nil
}

func TestHungNodeDoesNotBlockAppDelete(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	g := &Guard{Store: remoteAppStore{}, Remote: func(context.Context, string, string) ([]string, error) {
		close(entered)
		<-release
		return nil, context.DeadlineExceeded
	}}
	checked := make(chan error, 1)
	go func() {
		_, err := g.Check(context.Background(), false)
		checked <- err
	}()
	<-entered
	dropped := make(chan error, 1)
	go func() { dropped <- g.DropApp(context.Background(), "web") }()
	select {
	case err := <-dropped:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(10 * time.Second):
		t.Error("app delete waited on a hung node")
	}
	close(release)
	if err := <-checked; err != nil {
		t.Fatal(err)
	}
}
