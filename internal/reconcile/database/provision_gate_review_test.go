package database

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type resolvingStore struct {
	fakeStore
	resolved int
}

func (s *resolvingStore) SetDatabaseVolumeResolved(context.Context, string) error {
	s.resolved++
	s.db.VolumeResolved = true
	return nil
}

func TestProvision_ExistingContainerSettlesVolumeQuestion(t *testing.T) {
	cases := []struct {
		choice string
		want   int
	}{{choice: "", want: 1}, {choice: "reuse", want: 1}, {choice: "discard", want: 0}}
	for _, tc := range cases {
		t.Run("choice "+tc.choice, func(t *testing.T) {
			rt := &volumeRuntime{fakeRuntime: newFakeRuntime()}
			s := &resolvingStore{fakeStore: fakeStore{db: &store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7", ExistingVolume: tc.choice}}}
			c := New("main", s, rt)
			res, stop := c.settleVolume(context.Background(), s.db, "db-main-data", false)
			if s.resolved != tc.want || stop != (tc.want == 0) {
				t.Fatalf("resolved = %d stop = %v", s.resolved, stop)
			}
			if stop && !strings.Contains(res.Conditions[0].Message, "will then be deleted") {
				t.Fatalf("message must warn about deletion: %q", res.Conditions[0].Message)
			}
		})
	}
}
