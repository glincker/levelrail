package eventhook

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dataexport"
)

func TestVerifyHelper(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"a":1}`)
	hdr := dataexport.Sign("s-fake", now, body)
	if !Verify("s-fake", hdr, body, now.Add(time.Minute), 5*time.Minute) {
		t.Fatal("valid signature rejected")
	}
	if Verify("s-fake", hdr, []byte(`{"a":2}`), now, 5*time.Minute) {
		t.Fatal("tampered body accepted")
	}
	if Verify("s-fake", hdr, body, now.Add(6*time.Minute), 5*time.Minute) {
		t.Fatal("old timestamp accepted")
	}
	if Verify("other", hdr, body, now, 5*time.Minute) {
		t.Fatal("wrong secret accepted")
	}
}
