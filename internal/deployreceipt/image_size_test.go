package deployreceipt

import (
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/receiptsig"
)

func TestCompareImageSize(t *testing.T) {
	const mb = 1 << 20
	cases := []struct {
		name      string
		cur, prev int64
		prevID    string
		state     string
		grew      bool
		summary   string
	}{
		{"grew past threshold", 900 * mb, 180 * mb, "d1", receiptsig.ImageSizeCompared, true, "image grew from 180 MB to 900 MB"},
		{"small growth", 200 * mb, 180 * mb, "d1", receiptsig.ImageSizeCompared, false, "image grew from 180 MB to 200 MB"},
		{"shrank", 180 * mb, 900 * mb, "d1", receiptsig.ImageSizeCompared, false, "image shrank from 900 MB to 180 MB"},
		{"current unknown", 0, 180 * mb, "d1", receiptsig.ImageSizeUnknown, false, "image size unknown"},
		{"previous unknown", 180 * mb, 0, "d1", receiptsig.ImageSizeUnknown, false, "size of the previous deploy unknown"},
		{"first deploy", 180 * mb, 0, "", receiptsig.ImageSizeFirst, false, "no earlier successful deploy"},
	}
	for _, c := range cases {
		got := CompareImageSize(c.cur, c.prev, c.prevID, 50)
		if got.State != c.state || got.Grew != c.grew || !strings.Contains(got.Summary, c.summary) {
			t.Errorf("%s: got %+v", c.name, got)
		}
	}
	md := Markdown(Receipt{ImageSize: CompareImageSize(900*mb, 180*mb, "d1", 50)})
	if !strings.Contains(md, "image grew from 180 MB to 900 MB (over the 50% warning)") {
		t.Errorf("markdown = %s", md)
	}
}
