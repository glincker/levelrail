package backup

import (
	"bytes"
	"io"
	"testing"
	"testing/iotest"
)

func TestCompleteTarTail(t *testing.T) {
	data := bytes.Repeat([]byte{'a'}, tarBlockBytes)
	zeros := func(n int) []byte { return make([]byte, n) }
	tests := []struct {
		name string
		in   []byte
		want int
	}{
		{"whole archive is untouched", append(bytes.Clone(data), zeros(1024)...), 1536},
		{"short end marker is completed", append(bytes.Clone(data), zeros(722)...), 1536},
		{"cut inside a member is untouched", data[:300], 300},
		{"cut inside zero data is untouched", append(bytes.Clone(data), zeros(100)...), 612},
		{"empty stream", nil, 0},
	}
	for _, tc := range tests {
		for _, oneByte := range []bool{false, true} {
			var r io.Reader = bytes.NewReader(tc.in)
			if oneByte {
				r = iotest.OneByteReader(r)
			}
			got, err := io.ReadAll(completeTarTail(r))
			if err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			if len(got) != tc.want || !bytes.Equal(got[:len(tc.in)], tc.in) {
				t.Errorf("%s (one byte %v): got %d bytes, want %d", tc.name, oneByte, len(got), tc.want)
			}
		}
	}
}
