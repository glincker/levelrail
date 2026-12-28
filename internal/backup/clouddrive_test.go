package backup

import (
	"bytes"
	"context"
	"testing"
)

func TestCloudChunksOffsetsAndTotal(t *testing.T) {
	for _, size := range []int{0, 3, 8, 11} {
		data := bytes.Repeat([]byte("a"), size)
		var got []byte
		var last int64 = -1
		err := cloudChunks(context.Background(), bytes.NewReader(data), 4, func(b []byte, off, total int64) error {
			if off != int64(len(got)) {
				t.Fatalf("size %d: offset %d, want %d", size, off, len(got))
			}
			if total < 0 && len(b) != 4 {
				t.Fatalf("size %d: a middle block has %d bytes", size, len(b))
			}
			got, last = append(got, b...), total
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, data) || last != int64(size) {
			t.Fatalf("size %d: sent %d bytes, total %d", size, len(got), last)
		}
	}
}

func TestCloudNames(t *testing.T) {
	key := "databases/main/dump.gz"
	if got := keyFromName(flatName(key)); got != key {
		t.Fatalf("round trip gave %q", got)
	}
	arg, err := dropboxArg(map[string]string{"path": "/é"})
	if err != nil || arg != `{"path":"/\u00e9"}` {
		t.Fatalf("dropboxArg = %q, %v", arg, err)
	}
	for _, p := range []string{CloudGDrive, CloudDropbox, CloudOneDrive} {
		if CloudProvider(CloudEndpoint(p)) != p {
			t.Fatalf("endpoint of %s does not map back", p)
		}
	}
}
