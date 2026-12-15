package deploy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/imagesig"
)

type sigRecorder struct{ events []imagesig.Event }

func TestImageSignatureHookModes(t *testing.T) {
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		mode     string
		wantErr  bool
		wantKind string
	}{{imagesig.ModeEnforce, true, imagesig.OutcomeBlocked}, {imagesig.ModeWarn, false, imagesig.OutcomeWarned}} {
		rec := &sigRecorder{}
		gate := imagesig.Gate{
			Policy: func(context.Context, string) (string, []string, error) { return tc.mode, nil, nil },
			Registry: func(string, *docker.RegistryAuth, time.Duration) (imagesig.Registry, error) {
				return nil, errors.New("down")
			},
			Record: func(_ context.Context, e imagesig.Event) { rec.events = append(rec.events, e) },
		}
		p := &Pipeline{imageSig: gate}
		err := p.checkImageSignature(context.Background(), Request{ServiceName: "web"}, ImageResolution{Image: "example.com/a@" + digest, Digest: digest}, "")
		if (err != nil) != tc.wantErr || (tc.wantErr && !errors.Is(err, imagesig.ErrInvalid)) {
			t.Fatalf("%s: err = %v", tc.mode, err)
		}
		if len(rec.events) != 1 || rec.events[0].Outcome != tc.wantKind {
			t.Fatalf("%s: events = %+v", tc.mode, rec.events)
		}
	}
}
