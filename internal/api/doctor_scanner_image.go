package api

import (
	"context"

	"github.com/glincker/levelrail/internal/supplychain"
)

// doctorCheckScannerImage warns, never fails, when the scanner image is a bare
// tag, since a moved tag could change what judges your images.
func (rt *Router) doctorCheckScannerImage(context.Context) doctorCheckResource {
	const code, name = "scanner_image", "Scanner image pin"
	if rt.supplyChain == nil {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusUnknown, Message: "supply chain scanning is not configured"}
	}
	cfg := rt.supplyChain.Config()
	if !cfg.Enabled {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "scanning is turned off on this server"}
	}
	if supplychain.ImagePinnedByDigest(cfg.Image) {
		return doctorCheckResource{Code: code, Name: name, Status: doctorStatusOK, Message: "the scanner image is pinned by digest", Evidence: cfg.Image}
	}
	return doctorCheckResource{Code: code, Name: name, Status: doctorStatusWarn,
		Message:  "the scanner image is referenced by tag only, so a moved tag could swap the scanner",
		Evidence: cfg.Image,
		Fix:      "Set APP_SCANNER_IMAGE to the image with an @sha256: digest, for example name:tag@sha256:<digest>, or unset it to use the pinned default.",
		DocsPath: "/supply-chain"}
}
