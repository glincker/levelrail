package deployreceipt

import (
	"fmt"

	"github.com/glincker/levelrail/internal/receiptsig"
)

// ImageSize compares a deploy's image size with the previous successful one.
type ImageSize = receiptsig.ImageSize

func sizeText(b int64) string {
	// ref: c8e33800139b
	mb := float64(b) / (1 << 20)
	switch {
	case mb >= 1024:
		return fmt.Sprintf("%.1f GB", mb/1024)
	case mb >= 10:
		return fmt.Sprintf("%.0f MB", mb)
	}
	return fmt.Sprintf("%.1f MB", mb)
}

// CompareImageSize builds the receipt section; a size of 0 is unknown, never zero.
// Grew is set when the image gained at least warnPercent of the previous size.
func CompareImageSize(cur, prev int64, prevID string, warnPercent int) *ImageSize {
	s := &ImageSize{State: receiptsig.ImageSizeUnknown, Bytes: max(cur, 0), PreviousBytes: max(prev, 0), PreviousDeployID: prevID, WarnPercent: warnPercent}
	switch {
	case s.Bytes == 0:
		s.Summary = "image size unknown"
	case prevID == "":
		s.State, s.Summary = receiptsig.ImageSizeFirst, fmt.Sprintf("image is %s, no earlier successful deploy to compare", sizeText(s.Bytes))
	case s.PreviousBytes == 0:
		s.Summary = fmt.Sprintf("image is %s, size of the previous deploy unknown", sizeText(s.Bytes))
	default:
		s.State, s.DeltaBytes = receiptsig.ImageSizeCompared, s.Bytes-s.PreviousBytes
		verb := "grew"
		if s.DeltaBytes < 0 {
			verb = "shrank"
		}
		if s.DeltaBytes == 0 {
			s.Summary = "image size did not change, " + sizeText(s.Bytes)
			return s
		}
		s.Summary = fmt.Sprintf("image %s from %s to %s", verb, sizeText(s.PreviousBytes), sizeText(s.Bytes))
		s.Grew = s.DeltaBytes > 0 && float64(s.DeltaBytes)*100 >= float64(s.PreviousBytes)*float64(warnPercent)
	}
	return s
}
