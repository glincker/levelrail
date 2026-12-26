package hostpatch

import (
	"context"
	"errors"
	"testing"
)

func TestSystemRunnerRefusesOtherBinaries(t *testing.T) {
	for _, name := range []string{"/bin/sh", "apt-get", "/usr/bin/../../bin/sh", ""} {
		if _, code, err := (SystemRunner{}).Run(context.Background(), nil, name); !errors.Is(err, ErrBinaryNotAllowed) || code != -1 {
			t.Errorf("Run(%q) = %d, %v, want refusal", name, code, err)
		}
	}
}
