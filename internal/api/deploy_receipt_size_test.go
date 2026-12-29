package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/receiptsig"
)

func TestReceiptImageSize_NoSizeStoreSaysUnknown(t *testing.T) {
	got, err := (&Router{}).receiptImageSize(context.Background(), "dep_1")
	if err != nil || got.State != receiptsig.ImageSizeUnknown || got.Summary != "image size unknown" || got.WarnPercent != 50 {
		t.Fatalf("receiptImageSize() = %+v, %v", got, err)
	}
}
