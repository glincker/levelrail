package drivertest

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"

	"google.golang.org/protobuf/encoding/protojson"

	"github.com/glincker/levelrail/internal/build/driverpb"
)

// maxGoldenLine bounds one JSON line so a corrupt file cannot exhaust memory.
const maxGoldenLine = 1 << 20

// LoadGolden reads a JSON lines file of BuildEvent messages in protojson form,
// the format a driver in any language can emit or replay.
func LoadGolden(path string) ([]*driverpb.BuildEvent, error) {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var out []*driverpb.BuildEvent
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), maxGoldenLine)
	for n := 1; sc.Scan(); n++ {
		line := sc.Bytes()
		if len(line) == 0 {
			continue
		}
		ev := &driverpb.BuildEvent{}
		if err := protojson.Unmarshal(line, ev); err != nil {
			return nil, fmt.Errorf("%s line %d: %w", path, n, err)
		}
		out = append(out, ev)
	}
	return out, sc.Err()
}

// MarshalGolden renders events as JSON lines for a golden file.
func MarshalGolden(events []*driverpb.BuildEvent) ([]byte, error) {
	var out []byte
	for _, ev := range events {
		b, err := protojson.MarshalOptions{Multiline: false}.Marshal(ev)
		if err != nil {
			return nil, err
		}
		out = append(append(out, b...), '\n')
	}
	return out, nil
}
